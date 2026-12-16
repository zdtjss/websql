#!/usr/bin/env python3
"""
SQLite 数据库表结构自动对比与升级脚本
- 从 init SQL 文件读取源表结构定义
- 对比并更新目标数据库
- 操作前自动备份
- 支持: 新增表、新增列、新增索引、种子数据同步
- 用法: python3 db_migrate.py --db <target_db> --sql <init_sql> [--backup-dir <dir>]
"""

import argparse
import os
import re
import shutil
import sqlite3
import sys
from datetime import datetime


def backup_database(db_path, backup_dir):
    if not os.path.exists(db_path):
        print("[INFO] Target database does not exist, skip backup")
        return None

    os.makedirs(backup_dir, exist_ok=True)

    timestamp = datetime.now().strftime('%Y%m%d_%H%M%S')
    db_name = os.path.basename(db_path)
    backup_name = f"{os.path.splitext(db_name)[0]}_{timestamp}{os.path.splitext(db_name)[1]}"
    backup_path = os.path.join(backup_dir, backup_name)

    print(f"[BACKUP] Backing up database...")
    print(f"  Source: {db_path}")
    print(f"  Backup: {backup_path}")

    shutil.copy2(db_path, backup_path)

    if os.path.exists(backup_path):
        backup_size = os.path.getsize(backup_path)
        original_size = os.path.getsize(db_path)
        if backup_size == original_size:
            print(f"[BACKUP] Backup successful ({backup_size} bytes)")
            return backup_path
        else:
            print(f"[WARN] Backup file size mismatch")
            return backup_path
    else:
        print(f"[ERROR] Backup file not created")
        return None


def parse_sql_file(sql_file):
    with open(sql_file, 'r', encoding='utf-8') as f:
        content = f.read()

    tables = {}
    inserts = []
    indexes = {}

    for stmt in re.split(r';\s*\n', content):
        stmt = stmt.strip()
        if not stmt:
            continue

        create_match = re.match(
            r'CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["\']?(\w+)["\']?\s*\((.*)\)',
            stmt, re.IGNORECASE | re.DOTALL
        )
        if create_match:
            table_name = create_match.group(1).lower()
            columns_part = create_match.group(2)

            columns = {}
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

            for part in parts:
                part = part.strip()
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

        index_match = re.match(
            r'CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?["\']?(\w+)["\']?\s+ON\s+',
            stmt, re.IGNORECASE
        )
        if index_match:
            idx_name = index_match.group(1).lower()
            indexes[idx_name] = stmt.strip()
            continue

        insert_match = re.match(r'INSERT\s+(?:OR\s+\w+\s+)?INTO\s+', stmt, re.IGNORECASE)
        if insert_match:
            inserts.append(stmt.strip())

    return tables, inserts, indexes


def get_db_tables(db_path):
    conn = sqlite3.connect(db_path)
    cursor = conn.cursor()
    cursor.execute("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
    tables = {row[0].lower() for row in cursor.fetchall()}
    conn.close()
    return tables


def get_table_columns(db_path, table_name):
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
    conn = sqlite3.connect(db_path)
    cursor = conn.cursor()
    cursor.execute("SELECT name, sql FROM sqlite_master WHERE type='index' AND sql IS NOT NULL")
    indexes = {}
    for row in cursor.fetchall():
        indexes[row[0].lower()] = row[1]
    conn.close()
    return indexes


def migrate(db_path, sql_path, backup_dir):
    print("=" * 60)
    print("  SQLite Schema Migration Tool")
    print(f"  Source SQL : {sql_path}")
    print(f"  Target DB  : {db_path}")
    print(f"  Backup Dir : {backup_dir}")
    print("=" * 60)
    print()

    if not os.path.exists(sql_path):
        print(f"[ERROR] SQL file not found: {sql_path}")
        return 1

    db_exists = os.path.exists(db_path)

    backup_path = None
    if db_exists:
        backup_path = backup_database(db_path, backup_dir)
        print()

    source_tables, source_inserts, source_indexes = parse_sql_file(sql_path)
    print(f"[SOURCE] {len(source_tables)} tables, {len(source_indexes)} indexes, {len(source_inserts)} inserts")
    print()

    db_tables = get_db_tables(db_path) if db_exists else set()
    db_indexes = get_db_indexes(db_path) if db_exists else {}
    print(f"[TARGET] {len(db_tables)} tables, {len(db_indexes)} indexes")
    print()

    conn = sqlite3.connect(db_path)
    cursor = conn.cursor()

    changes = 0
    errors = 0

    new_tables = set(source_tables.keys()) - db_tables
    if new_tables:
        print(f"[NEW TABLE] {len(new_tables)} table(s): {', '.join(sorted(new_tables))}")
        for table_name in sorted(new_tables):
            raw_sql = source_tables[table_name]['raw_sql']
            print(f"  Creating {table_name} ...")
            try:
                cursor.execute(raw_sql)
                changes += 1
                print(f"    [OK] Created")
            except Exception as e:
                print(f"    [ERROR] {e}")
                errors += 1
        print()

    common_tables = set(source_tables.keys()) & db_tables
    if common_tables:
        print(f"[DIFF] Comparing {len(common_tables)} common table(s)")
        for table_name in sorted(common_tables):
            source_cols = source_tables[table_name]['columns']
            target_cols = get_table_columns(db_path, table_name)

            added_cols = set(source_cols.keys()) - set(target_cols.keys())
            removed_cols = set(target_cols.keys()) - set(source_cols.keys())

            if added_cols:
                print(f"  {table_name}: +{len(added_cols)} col(s) [{', '.join(sorted(added_cols))}]")
                for col_name in sorted(added_cols):
                    col_def = source_cols[col_name]
                    sql = f"ALTER TABLE {table_name} ADD COLUMN {col_name} {col_def}"
                    try:
                        cursor.execute(sql)
                        changes += 1
                        print(f"    [OK] {sql}")
                    except Exception as e:
                        print(f"    [ERROR] {e}")
                        errors += 1

            if removed_cols:
                print(f"  {table_name}: -{len(removed_cols)} col(s) [{', '.join(sorted(removed_cols))}]")
                print(f"    [WARN] SQLite does not support DROP COLUMN, these will be kept")

            if not added_cols and not removed_cols:
                print(f"  {table_name}: no changes")
        print()

    new_indexes = set()
    for idx_name, idx_sql in source_indexes.items():
        if idx_name not in db_indexes:
            new_indexes.add(idx_name)

    if new_indexes:
        print(f"[NEW INDEX] {len(new_indexes)} index(es): {', '.join(sorted(new_indexes))}")
        for idx_name in sorted(new_indexes):
            idx_sql = source_indexes[idx_name]
            print(f"  Creating {idx_name} ...")
            try:
                cursor.execute(idx_sql)
                changes += 1
                print(f"    [OK] Created")
            except Exception as e:
                print(f"    [ERROR] {e}")
                errors += 1
        print()

    extra_tables = db_tables - set(source_tables.keys())
    if extra_tables:
        print(f"[EXTRA] {len(extra_tables)} table(s) only in target: {', '.join(sorted(extra_tables))}")
        print("  (will NOT be deleted)")
        print()

    if source_inserts:
        print(f"[SEED DATA] Processing {len(source_inserts)} INSERT statement(s)")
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
            print(f"  {inserted_count} row(s) inserted")
        if skipped_count > 0:
            print(f"  {skipped_count} row(s) skipped (already exist)")
        print()

    if errors > 0:
        conn.rollback()
        print(f"[FAILED] {errors} error(s) occurred, all changes rolled back")
        if backup_path:
            print(f"[INFO] Backup preserved: {backup_path}")
    elif changes > 0:
        conn.commit()
        print(f"[SUCCESS] {changes} change(s) committed")
        if backup_path:
            print(f"[INFO] Backup preserved: {backup_path}")
    else:
        print("[SUCCESS] Schema is already up to date, no changes needed")
        if backup_path:
            try:
                os.remove(backup_path)
                print(f"[INFO] Unnecessary backup removed")
            except OSError:
                pass

    conn.close()
    return 0 if errors == 0 else 1


def main():
    parser = argparse.ArgumentParser(description="SQLite Schema Auto-Migration Tool")
    parser.add_argument("--db", required=True, help="Path to target SQLite database")
    parser.add_argument("--sql", required=True, help="Path to init SQL file (source schema)")
    parser.add_argument("--backup-dir", default=None, help="Directory for backups (default: same dir as db)")
    args = parser.parse_args()

    if not args.backup_dir:
        args.backup_dir = os.path.dirname(os.path.abspath(args.db)) or "."

    return migrate(args.db, args.sql, args.backup_dir)


if __name__ == "__main__":
    sys.exit(main())