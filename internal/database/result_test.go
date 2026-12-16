package database

import (
	"testing"

	"github.com/jmoiron/sqlx"
)

func TestGetResultRowsLimited(t *testing.T) {
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开 sqlite 失败：%v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER, name TEXT)`); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	for i := 1; i <= 10; i++ {
		if _, err := db.Exec(`INSERT INTO t (id, name) VALUES (?, ?)`, i, "n"); err != nil {
			t.Fatalf("插入失败：%v", err)
		}
	}
	rows, err := db.Queryx(`SELECT id, name FROM t ORDER BY id`)
	if err != nil {
		t.Fatalf("查询失败：%v", err)
	}
	defer rows.Close()

	data, truncated, err := GetResultRowsLimited("sqlite", rows, 3)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(data) != 3 || !truncated {
		t.Fatalf("期望 3 行且截断，实际 rows=%d truncated=%v", len(data), truncated)
	}
}

func BenchmarkGetResultRows(b *testing.B) {
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		b.Fatalf("打开 sqlite 失败：%v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER, name TEXT)`); err != nil {
		b.Fatalf("建表失败：%v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		b.Fatalf("开启事务失败：%v", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO t (id, name) VALUES (?, ?)`)
	if err != nil {
		b.Fatalf("准备插入失败：%v", err)
	}
	for i := 1; i <= 500; i++ {
		if _, err := stmt.Exec(i, "bench-row"); err != nil {
			b.Fatalf("插入失败：%v", err)
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		b.Fatalf("提交失败：%v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := db.Queryx(`SELECT id, name FROM t ORDER BY id`)
		if err != nil {
			b.Fatalf("查询失败：%v", err)
		}
		if _, err := GetResultRows("sqlite", rows); err != nil {
			_ = rows.Close()
			b.Fatalf("读取失败：%v", err)
		}
		_ = rows.Close()
	}
}
