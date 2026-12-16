package sqleditor

import (
	"sync"
	"time"
	"websql/internal/pkg/dbaccess"

	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/safego"
)

type historyRecord struct {
	Id            string
	User          string
	ConnId        string
	OperationType string
	ExecTime      time.Time
	ExecSql       string
	Data          string
}

type asyncHistoryWriter struct {
	ch     chan *historyRecord
	once   sync.Once
	closed bool
	mu     sync.Mutex
}

var historyWriter = &asyncHistoryWriter{
	ch: make(chan *historyRecord, 4096),
}

var historyStartOnce sync.Once

// StartHistoryWriter 启动历史记录异步消费协程（幂等）。
// 由应用启动阶段显式调用，不再依赖包初始化隐式启动。
func StartHistoryWriter() {
	historyStartOnce.Do(func() {
		safego.GoWithName("sql-history-consumer", historyWriter.consume)
	})
}

func (w *asyncHistoryWriter) enqueue(record *historyRecord) {
	// 持锁完成「closed 检查 + 非阻塞发送」，避免 shutdown 在解锁后 close(w.ch) 引发 send-on-closed panic
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	sent := false
	select {
	case w.ch <- record:
		sent = true
	default:
	}
	w.mu.Unlock()

	if !sent {
		logger.Errorf("历史记录队列已满，丢弃记录: %s", record.ExecSql[:min(100, len(record.ExecSql))])
	}
}

func (w *asyncHistoryWriter) consume() {
	batch := make([]*historyRecord, 0, 64)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case record, ok := <-w.ch:
			if !ok {
				w.flushBatch(batch)
				return
			}
			batch = append(batch, record)
			if len(batch) >= 64 {
				w.flushBatch(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			if len(batch) > 0 {
				w.flushBatch(batch)
				batch = batch[:0]
			}
		}
	}
}

func (w *asyncHistoryWriter) flushBatch(batch []*historyRecord) {
	if len(batch) == 0 {
		return
	}
	db := dbaccess.Get()
	if db == nil {
		return
	}

	err := database.RetryOnBusy(func() error {
		tx, err := db.Beginx()
		if err != nil {
			return err
		}

		insertSQL := "insert into t_history (id,user,conn_id,operation_type,exec_time,exec_sql,data) values(?,?,?,?,?,?,?)"
		stmt, err := tx.Preparex(insertSQL)
		if err != nil {
			tx.Rollback()
			return err
		}
		defer stmt.Close()

		for _, r := range batch {
			// 空快照写 SQL NULL：MySQL 的 json 列不接受字符串 "NULL"，
			// 旧写法会让整批插入失败（MySQL/MariaDB 下执行历史恒为空）。
			var dataVal any
			if r.Data != "" {
				dataVal = r.Data
			}
			_, err := stmt.Exec(r.Id, r.User, r.ConnId, r.OperationType, r.ExecTime, r.ExecSql, dataVal)
			if err != nil {
				tx.Rollback()
				return err
			}
		}

		if err := tx.Commit(); err != nil {
			return err
		}
		return nil
	}, 3, 100*time.Millisecond)

	if err != nil {
		logger.Errorf("历史记录写入失败(已重试): %v", err)
	}
}

func ShutdownHistoryWriter() {
	historyWriter.once.Do(func() {
		historyWriter.mu.Lock()
		historyWriter.closed = true
		close(historyWriter.ch)
		historyWriter.mu.Unlock()
	})
}
