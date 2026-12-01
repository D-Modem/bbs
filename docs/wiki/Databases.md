The BBS keeps these items in one database: its users, messages, mail,
file records, the state of FidoNet and news, tokens and keys. The
database can be:

- **SQLite**, the default: one file, with no other program to run.
- **PostgreSQL** 12 or later.
- **MySQL** 8.0 or later.
- **MariaDB** 10.11 or later (10.6 also operates, with one difference.
  Refer to the text below).

The BBS always keeps the files of the file areas on disk (in
`files_dir`), not in the database. We test the BBS with PostgreSQL 16,
MySQL 8.4, and MariaDB 11.4, 10.11 and 10.6.

## Configure the database

Put the database in the `[database]` section. Each part of the
connection has its own key:

| Key | Value |
|---|---|
| `driver` | `sqlite`, `postgres`, `mysql` or `mariadb` |
| `host` | The name or address of the server. You can add the port after a colon (`db.example.org:5433`). |
| `port` | The port of the server. The default is 5432 (`postgres`) or 3306 (`mysql`, `mariadb`). |
| `socket` | A unix socket. Use it in place of `host` and `port`. For `postgres`, the directory of the socket (`/run/postgresql`). For `mysql` and `mariadb`, the path of the socket (`/run/mysqld/mysqld.sock`). |
| `username` | The user name on the server. |
| `password` | The password on the server. |
| `database` | The name of the database on the server. For `sqlite`, the path of the file. |
| `options` | More options of the driver, as `key=value`. Put a space between two options. |

Type each value as it is. Do not encode the password. The BBS encodes
all of the parts when it connects. Thus, a password can contain all
characters, for example `^`, `@`, `/`, `#`, `%` and `:`. Use quotes
(`"..."`) only to keep spaces at the start or at the end of a value.

SQLite:

```ini
[database]
driver = sqlite
database = /var/lib/bbs/bbs.db
```

PostgreSQL:

```ini
[database]
driver = postgres
host = db.example.org
username = bbs
password = s3cr^t/pass
database = bbs
options = sslmode=require search_path=bbs
```

MySQL or MariaDB, on a unix socket:

```ini
[database]
driver = mariadb
socket = /run/mysqld/mysqld.sock
username = bbs
password = s3cr^t/pass
database = bbs
```

The options for `postgres` are the options of pgx (for example
`sslmode`, `search_path`, `connect_timeout`). The options for `mysql`
and `mariadb` are the options of go-sql-driver (for example `tls=true`,
`timeout=5s`). The BBS also finds MariaDB when `driver` is `mysql`.

If the SQLite file does not exist, the BBS makes it (mode 0600).

`bbs config` shows the keys under **System configuration**, below the
heading **Database**.

### The old form: one address

Before `[database]`, the BBS read the database as one address in
`[general]`. The BBS still reads this form:

| `[general] database` | Engine |
|---|---|
| a path (or `sqlite:PATH`) | SQLite |
| `postgres://user:password@host/db?options` | PostgreSQL, in the form of pgx |
| `mysql://user:password@host:port/db?options` | MySQL |
| `mariadb://...`, `mariadb:DSN` | MariaDB |
| `mysql:DSN` | MySQL in the form of go-sql-driver: `mysql:bbs:PASSWORD@unix(/run/mysqld/mysqld.sock)/bbs` |

In the old form, the BBS also encodes a password that is not encoded.
When the file has `[database]`, the BBS does not use `[general]
database`. `bbs check` and the log then show a warning. To stop the
warning, remove `database` from `[general]`.

The BBS creates its tables when it starts, or with `bbs init`. It adds
the columns of later versions. On PostgreSQL, MySQL and MariaDB, the
database must already exist. The user of the BBS must own it or have
`CREATE` in it. On PostgreSQL, the BBS also creates a collation,
`nocase`. Thus, names match with upper or lower case.

Logs and `bbs check` show the address of the database, with `xxxxx` in
place of the password. The configuration file contains the password in clear text.
Thus, keep the file at mode 0640, with the group of the BBS as the owner.

## What differs

The differences are very small. This is intentional. The BBS has one version of
its SQL. Each engine gets its own form of the parts that are different
(ids, placeholders, upserts, booleans, and the rules for duplicates).

- **Names** (users, areas, files) match with upper or lower case on all
  three engines. Letters with accents are not the same as their plain
  letters (René is not Rene). SQLite folds the case of ASCII letters
  only: `RENÉ` finds René on PostgreSQL and MySQL, but not on SQLite.
- **MySQL** keeps names, Message-IDs and other indexed text in
  `VARCHAR(255)`, descriptions and similar text in `VARCHAR(1024)`, and
  messages in `MEDIUMTEXT` (16 MB). The connection of the BBS sets the
  necessary SQL mode (`ANSI_QUOTES`, strict). It does not use the default
  of the server.
- **MariaDB** is the same as MySQL for the BBS, but its collations are
  different. The BBS selects the collation when it connects: the
  collations of UCA 14.0 (`utf8mb4_uca1400_as_ci`, 10.10 and later).
  These match names as MySQL does. MariaDB 10.6 (out of support since
  July 2026) has no collation that ignores case but not accents. On 10.6,
  names ignore both (René *is* Rene, and only one of them can be a
  user). `bbs check` and the log tell you which collation the BBS uses.
- **SQLite** uses one connection (it accepts one writer at a time). The
  servers use up to ten.

## Move to a different engine

```
bbs db copy postgres://bbs:PASSWORD@db.example.org/bbs
```

This command copies all tables of the configured database into a new,
empty database (prepared as `bbs init` does). It keeps the ids. Stop the
BBS before the copy starts. Give the new database as one address (the
old form). When the copy is complete, set `[database]` to the new
database. The copy operates in all directions: SQLite to
PostgreSQL, MySQL to SQLite, PostgreSQL to MySQL, and other directions.

## Backups

`bbs backup` (or a daily backup that you set with `at` in `[backup]`)
copies the full database while callers are on. It also copies the
configuration and the files. Refer to [Backups](Backups). The tools of a
database server also operate, for example `pg_dump` or
`mysqldump --single-transaction`.

**See also:** [Configuration](Configuration), [Running](Running), [Development](Development)
