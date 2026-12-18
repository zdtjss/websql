/**
 * 数据库类型展示名称：存储值为小写，界面展示用标准命名（如 mysql → MySQL）。
 */
const DB_TYPE_LABELS: Record<string, string> = {
  mysql: 'MySQL',
  mariadb: 'MariaDB',
  oracle: 'Oracle',
  sqlite: 'SQLite',
}

export function dbTypeLabel(type?: string): string {
  if (!type) return ''
  return DB_TYPE_LABELS[type.toLowerCase()] || type
}

/**
 * 从数据库版本串中提取简洁的版本号，无法识别时原样返回：
 * - Oracle BANNER（如 "Oracle Database 12c Enterprise Edition Release 12.1.0.2.0 - 64bit Production"）→ 12.1.0.2.0
 * - MariaDB（如 "5.5.5-10.6.16-MariaDB-..."）→ 10.6.16
 * - MySQL（如 "8.0.36-log"）/ SQLite（如 "3.45.1"）→ 8.0.36 / 3.45.1
 */
export function dbVersionText(version?: string | null): string {
  const raw = String(version || '').trim()
  if (!raw) return ''
  const release = raw.match(/Release\s+([\d.]+)/i)
  if (release) return release[1]
  const mariadb = raw.match(/(\d+(?:\.\d+)+)-MariaDB/i)
  if (mariadb) return mariadb[1]
  const leading = raw.match(/^(\d+(?:\.\d+)+)/)
  if (leading) return leading[1]
  return raw
}

/** 标准数据库名 + 版本号（如 "MySQL 8.0.36"），缺失项自动省略 */
export function dbIdentityText(dbType?: string, dbVersion?: string | null): string {
  return [dbTypeLabel(dbType), dbVersionText(dbVersion)].filter(Boolean).join(' ')
}
