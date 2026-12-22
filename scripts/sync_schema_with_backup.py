"""
SQLite 表结构自动对比更新脚本
- 从 migrations/sqlite_full.sql 读取源表结构定义
- 对比并更新 nway.sqlite3.db 目标数据库
- 操作前自动整库备份
- 执行成功后保留备份文件
"""
import sqlite3
import re
import os
import sys
import shutil
from datetime import datetime

# Windows 控制台编码处理
if sys.platform == 'win32':
    import codecs
    sys.stdout = codecs.getwriter('utf-8')(sys.stdout.buffer, 'strict')
    sys.stderr = codecs.getwriter('utf-8')(sys.stderr.buffer, 'strict')

# 文件路径配置
SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
SQL_FILE = os.path.join(SCRIPT_DIR, 'migrations', 'sqlite_full.sql')
DB_FILE = os.path.join(SCRIPT_DIR, 'D:\\workspace\\WebSQL2\\nway.sqlite3.db')
BACKUP_DIR = os.path.join(SCRIPT_DIR, 'backups')


def backup_database(db_path):
    """备份数据库，返回备份文件路径"""
    if not os.path.exists(db_path):
        print("[INFO] 目标数据库不存在，无需备份")
        return None
    
    # 创建备份目录
    os.makedirs(BACKUP_DIR, exist_ok=True)
    
    # 生成备份文件名（包含时间戳）
    timestamp = datetime.now().strftime('%Y%m%d_%H%M%S')
    db_name = os.path.basename(db_path)
    backup_name = f"{os.path.splitext(db_name)[0]}_{timestamp}{os.path.splitext(db_name)[1]}"
    backup_path = os.path.join(BACKUP_DIR, backup_name)
    
    # 执行备份
    print(f"[BACKUP] 正在备份数据库...")
    print(f"  源文件: {db_path}")
    print(f"  备份到: {backup_path}")
    
    try:
        shutil.copy2(db_path, backup_path)
        
        # 验证备份文件
        if os.path.exists(backup_path):
            backup_size = os.path.getsize(backup_path)
            original_size = os.path.getsize(db_path)
            if backup_size == original_size:
                print(f"[BACKUP] 备份成功 ({backup_size} bytes)")
                return backup_path
            else:
                print(f"[WARN] 备份文件大小不匹配，可能存在问题")
                return backup_path
        else:
            print(f"[ERROR] 备份文件未创建成功")
            return None
    except Exception as e:
        print(f"[ERROR] 备份失败: {e}")
        return None


def parse_sql_file(sql_file):
    """解析 SQL 文件，提取表结构定义和 INSERT 语句"""
    with open(sql_file, 'r', encoding='utf-8') as f:
        content = f.read()
    
    tables = {}
    inserts = []
    indexes = {}
    
    # 按分号分割语句
    for stmt in re.split(r';\s*\n', content):
        stmt = stmt.strip()
        if not stmt:
            continue
        
        # 解析 CREATE TABLE
        create_match = re.match(
            r'CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["\']?(\w+)["\']?\s*\((.*)\)',
            stmt, re.IGNORECASE | re.DOTALL
        )
        if create_match:
            table_name = create_match.group(1).lower()
            columns_part = create_match.group(2)
            
            columns = {}
            # 按逗号分割列定义（注意处理括号内的逗号）
            depth = 0
            current = ""
            parts = []
            for char in columns_part:
                if char == '(':
                    depth += 1
                    current += char
                elif char == ')':
                    depth -= 1
                    current += char
                elif char == ',' and depth == 0:
                    parts.append(current.strip())
                    current = ""
                else:
                    current += char
            if current.strip():
                parts.append(current.strip())
            
            # 解析每一列
            for part in parts:
                part = part.strip()
                # 跳过表级约束
                if re.match(r'^(PRIMARY\s+KEY|UNIQUE|FOREIGN\s+KEY|CHECK|CONSTRAINT)', part, re.IGNORECASE):
                    continue
                
                col_match = re.match(r'["\']?(\w+)["\']?\s+(.+)', part, re.IGNORECASE | re.DOTALL)
                if col_match:
                    col_name = col_match.group(1).lower()
                    col_def = col_match.group(2).strip()
                    columns[col_name] = col_def
            
            tables[table_name] = {
                'name': table_name,
                'columns': columns,
                'raw_sql': stmt.strip(),
            }
            continue
        
        # 解析 CREATE INDEX
        index_match = re.match(
            r'CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?["\']?(\w+)["\']?\s+ON\s+',
            stmt, re.IGNORECASE
        )
        if index_match:
            idx_name = index_match.group(1).lower()
            indexes[idx_name] = stmt.strip()
            continue
        
        # 解析 INSERT 语句
        insert_match = re.match(r'INSERT\s+(?:OR\s+\w+\s+)?INTO\s+', stmt, re.IGNORECASE)
        if insert_match:
            inserts.append(stmt.strip())
    
    return tables, inserts, indexes


def get_db_tables(db_path):
    """获取数据库中的所有表名"""
    conn_str = f"file:{db_path}?mode=ro"
    conn = sqlite3.connect(conn_str, uri=True)
    cursor = conn.cursor()
    cursor.execute("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
    tables = {row[0].lower() for row in cursor.fetchall()}
    conn.close()
    return tables


def get_table_columns(db_path, table_name):
    """获取指定表的列信息"""
    conn = sqlite3.connect(db_path)
    cursor = conn.cursor()
    cursor.execute(f"PRAGMA table_info({table_name})")
    columns = {}
    for row in cursor.fetchall():
        col_name = row[1].lower()
        col_type = row[2].upper() if row[2] else ''
        notnull = 'NOT NULL' if row[3] else ''
        default_val = row[4]
        pk = row[5]
        
        col_def = col_type
        if pk:
            col_def += ' PRIMARY KEY'
        if notnull and not pk:
            col_def += ' NOT NULL'
        if default_val is not None:
            col_def += f' DEFAULT {default_val}'
        
        columns[col_name] = col_def
    conn.close()
    return columns


def get_db_indexes(db_path):
    """获取数据库中的所有索引"""
    conn = sqlite3.connect(db_path)
    cursor = conn.cursor()
    cursor.execute("SELECT name, sql FROM sqlite_master WHERE type='index' AND sql IS NOT NULL")
    indexes = {}
    for row in cursor.fetchall():
        indexes[row[0].lower()] = row[1]
    conn.close()
    return indexes


def sync_schema():
    """执行表结构同步"""
    print("=" * 70)
    print("SQLite 表结构自动对比更新工具")
    print(f"源 SQL: {SQL_FILE}")
    print(f"目标数据库: {DB_FILE}")
    print(f"备份目录: {BACKUP_DIR}")
    print("=" * 70)
    print()
    
    # 检查源文件
    if not os.path.exists(SQL_FILE):
        print(f"[ERROR] SQL 文件不存在: {SQL_FILE}")
        return 1
    
    # 步骤1: 备份数据库
    backup_path = backup_database(DB_FILE)
    print()
    
    # 步骤2: 解析源 SQL 文件
    source_tables, source_inserts, source_indexes = parse_sql_file(SQL_FILE)
    print(f"[SOURCE] SQL 文件中定义了:")
    print(f"  - {len(source_tables)} 个表: {', '.join(sorted(source_tables.keys()))}")
    print(f"  - {len(source_indexes)} 个索引")
    print(f"  - {len(source_inserts)} 条 INSERT 语句")
    print()
    
    # 步骤3: 获取目标数据库表结构
    db_tables = get_db_tables(DB_FILE) if os.path.exists(DB_FILE) else set()
    db_indexes = get_db_indexes(DB_FILE) if os.path.exists(DB_FILE) else {}
    print(f"[TARGET] 目标数据库中有:")
    print(f"  - {len(db_tables)} 个表: {', '.join(sorted(db_tables))}")
    print(f"  - {len(db_indexes)} 个索引")
    print()
    
    # 步骤4: 执行同步
    conn = sqlite3.connect(DB_FILE)
    cursor = conn.cursor()
    
    changes = 0
    errors = 0
    
    # 4.1 新增表
    new_tables = set(source_tables.keys()) - db_tables
    if new_tables:
        print(f"[CREATE] 新增 {len(new_tables)} 个表: {', '.join(sorted(new_tables))}")
        for table_name in sorted(new_tables):
            raw_sql = source_tables[table_name]['raw_sql']
            print(f"  创建表 {table_name} ...")
            try:
                cursor.execute(raw_sql)
                changes += 1
                print(f"    [OK] 表 {table_name} 创建成功")
            except Exception as e:
                print(f"    [ERROR] 创建表 {table_name} 失败: {e}")
                errors += 1
        print()
    
    # 4.2 对比共同表的列差异
    common_tables = set(source_tables.keys()) & db_tables
    if common_tables:
        print(f"[DIFF] 对比 {len(common_tables)} 个共同表的列结构")
        for table_name in sorted(common_tables):
            source_cols = source_tables[table_name]['columns']
            target_cols = get_table_columns(DB_FILE, table_name)
            
            added_cols = set(source_cols.keys()) - set(target_cols.keys())
            if added_cols:
                print(f"  表 {table_name} 需要新增列: {', '.join(sorted(added_cols))}")
                for col_name in sorted(added_cols):
                    col_def = source_cols[col_name]
                    sql = f"ALTER TABLE {table_name} ADD COLUMN {col_name} {col_def}"
                    print(f"    执行: {sql}")
                    try:
                        cursor.execute(sql)
                        changes += 1
                        print(f"    [OK] 列 {col_name} 添加成功")
                    except Exception as e:
                        print(f"    [ERROR] 添加列 {col_name} 失败: {e}")
                        errors += 1
            else:
                print(f"  表 {table_name} 结构一致，无需变更")
        print()
    
    # 4.3 新增索引
    new_indexes = set()
    for idx_name, idx_sql in source_indexes.items():
        if idx_name not in db_indexes:
            new_indexes.add(idx_name)
    
    if new_indexes:
        print(f"[INDEX] 新增 {len(new_indexes)} 个索引: {', '.join(sorted(new_indexes))}")
        for idx_name in sorted(new_indexes):
            idx_sql = source_indexes[idx_name]
            print(f"  创建索引 {idx_name} ...")
            try:
                cursor.execute(idx_sql)
                changes += 1
                print(f"    [OK] 索引 {idx_name} 创建成功")
            except Exception as e:
                print(f"    [ERROR] 创建索引 {idx_name} 失败: {e}")
                errors += 1
        print()
    
    # 4.4 检查仅目标库存在的表
    extra_tables = db_tables - set(source_tables.keys())
    if extra_tables:
        print(f"[EXTRA] 仅目标库存在的 {len(extra_tables)} 个表: {', '.join(sorted(extra_tables))}")
        print("  (不会自动删除，如需删除请手动操作)")
        print()
    
    # 步骤5: 执行 INSERT 语句
    if source_inserts:
        print(f"[DATA] 执行 {len(source_inserts)} 条 INSERT 语句")
        inserted_count = 0
        skipped_count = 0
        for insert_sql in source_inserts:
            try:
                cursor.execute(insert_sql)
                if cursor.rowcount > 0:
                    inserted_count += 1
                    changes += 1
            except sqlite3.IntegrityError:
                skipped_count += 1
            except sqlite3.Error as e:
                print(f"  [WARN] {e}")
                errors += 1
        
        if inserted_count > 0:
            print(f"  插入 {inserted_count} 条数据")
        if skipped_count > 0:
            print(f"  跳过 {skipped_count} 条（已存在）")
        print()
    
    # 步骤6: 提交或回滚
    if errors > 0:
        conn.rollback()
        print(f"[ERROR] 同步过程中出现 {errors} 个错误，已回滚所有更改")
        print(f"[INFO] 备份文件已保留: {backup_path}")
    elif changes > 0:
        conn.commit()
        print(f"[SUCCESS] 同步完成，共 {changes} 项变更已提交")
        if backup_path:
            print(f"[INFO] 备份文件已保留: {backup_path}")
    else:
        print("[SUCCESS] 表结构完全一致，无需同步")
        if backup_path:
            print(f"[INFO] 备份文件已保留: {backup_path}")
    
    conn.close()
    return 0 if errors == 0 else 1


if __name__ == '__main__':
    exit_code = sync_schema()
    print()
    if exit_code == 0:
        print("同步成功！")
    else:
        print("同步失败，请检查错误信息")
    sys.exit(exit_code)
