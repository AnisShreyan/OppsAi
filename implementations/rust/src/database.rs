use anyhow::{Context, Result, ensure};
use rusqlite::{Connection, TransactionBehavior};
use std::{
    fs::{DirBuilder, File, OpenOptions},
    os::{
        fd::AsRawFd,
        unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt, PermissionsExt},
    },
    path::Path,
    thread,
    time::{Duration, Instant},
};

pub mod sql {
    include!(concat!(env!("OUT_DIR"), "/shared_sql.rs"));
}

pub fn open(directory: &Path) -> Result<Connection> {
    DirBuilder::new()
        .recursive(true)
        .mode(0o700)
        .create(directory)?;
    let info = directory.symlink_metadata()?;
    // geteuid reads the current process identity without changing it.
    let uid = unsafe { libc::geteuid() };
    ensure!(
        info.is_dir() && info.uid() == uid && info.permissions().mode() & 0o077 == 0,
        "data directory must be owned by the service user and inaccessible to group and others"
    );

    let lock = private_file(&directory.join("migrations.lock"))?;
    lock_migrations(&lock)?;
    let path = directory.join("opps.sqlite3");
    drop(private_file(&path)?);
    let mut db = Connection::open(path)?;
    db.busy_timeout(Duration::from_secs(5))?;
    db.pragma_update(None, "foreign_keys", "ON")?;
    db.pragma_update(None, "journal_mode", "WAL")?;
    migrate(&mut db)?;
    Ok(db)
}

fn private_file(path: &Path) -> Result<File> {
    let file = OpenOptions::new()
        .read(true)
        .write(true)
        .create(true)
        .mode(0o600)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)
        .with_context(|| format!("open {}", path.display()))?;
    let info = file.metadata()?;
    ensure!(
        info.is_file() && info.permissions().mode() & 0o077 == 0,
        "SQLite and its migration lock must be private regular files"
    );
    Ok(file)
}

fn lock_migrations(file: &File) -> Result<()> {
    let deadline = Instant::now() + Duration::from_secs(15);
    loop {
        // Match the Go runtime's advisory flock on the open migration lock file.
        if unsafe { libc::flock(file.as_raw_fd(), libc::LOCK_EX | libc::LOCK_NB) } == 0 {
            return Ok(());
        }
        let error = std::io::Error::last_os_error();
        if !matches!(
            error.kind(),
            std::io::ErrorKind::WouldBlock | std::io::ErrorKind::Interrupted
        ) || Instant::now() >= deadline
        {
            return Err(error).context("lock migrations");
        }
        thread::sleep(Duration::from_millis(50));
    }
}

fn migrate(db: &mut Connection) -> Result<()> {
    let tx = db.transaction_with_behavior(TransactionBehavior::Immediate)?;
    tx.execute_batch(
        "CREATE TABLE IF NOT EXISTS goose_db_version (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            version_id INTEGER NOT NULL,
            is_applied INTEGER NOT NULL,
            tstamp TIMESTAMP DEFAULT (datetime('now'))
        );
        INSERT INTO goose_db_version (version_id, is_applied)
        SELECT 0, 1 WHERE NOT EXISTS (SELECT 1 FROM goose_db_version);",
    )?;
    let applied = {
        let mut ledger = tx.prepare(
            "SELECT version_id FROM goose_db_version AS v
             WHERE is_applied = 1 AND id = (
                SELECT max(id) FROM goose_db_version WHERE version_id = v.version_id
             ) ORDER BY version_id",
        )?;
        ledger
            .query_map([], |row| row.get::<_, i64>(0))?
            .collect::<rusqlite::Result<Vec<_>>>()?
    };
    let supported: Vec<_> = std::iter::once(0)
        .chain(sql::MIGRATIONS.iter().map(|(version, _)| *version))
        .collect();
    ensure!(
        supported.starts_with(&applied) && applied.first() == Some(&0),
        "SQLite migration history is incompatible with this executable"
    );
    for (version, up) in sql::MIGRATIONS.iter().skip(applied.len() - 1) {
        tx.execute_batch(up)
            .with_context(|| format!("apply shared migration {version}"))?;
        tx.execute(
            "INSERT INTO goose_db_version (version_id, is_applied) VALUES (?1, 1)",
            [version],
        )?;
    }
    tx.commit()?;
    Ok(())
}
