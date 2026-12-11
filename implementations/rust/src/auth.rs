use crate::database::sql;
use anyhow::anyhow;
use argon2::{Algorithm, Argon2, Params, Version};
use base64::{Engine, engine::general_purpose::STANDARD_NO_PAD};
use rusqlite::{Connection, OptionalExtension, TransactionBehavior, named_params, params};
use serde::Serialize;
use sha2::{Digest, Sha256};
use std::{
    sync::{Mutex, MutexGuard},
    time::{SystemTime, UNIX_EPOCH},
};
use subtle::ConstantTimeEq;
use thiserror::Error;

pub const SESSION_LIFETIME: i64 = 12 * 60 * 60;
const SETUP_LIFETIME: i64 = 15 * 60;
pub const MAX_PASSWORD_BYTES: usize = 256;
const PHC_PREFIX: &str = "$argon2id$v=19$m=19456,t=2,p=1$";

#[derive(Debug, Error)]
pub enum Error {
    #[error("invalid credentials")]
    InvalidCredentials,
    #[error("invalid session")]
    InvalidSession,
    #[error("permission denied")]
    PermissionDenied,
    #[error(
        "use a username of 3–32 ASCII letters, digits, underscores or hyphens and a password of 12–256 bytes"
    )]
    InvalidInput,
    #[error("setup is already complete")]
    SetupComplete,
    #[error("create the administrator with opps setup before resetting the password")]
    SetupRequired,
    #[error("password must be valid UTF-8 and 12–256 bytes")]
    InvalidPassword,
    #[error("session no longer stored")]
    SessionGone,
    #[error(transparent)]
    Database(#[from] rusqlite::Error),
    #[error(transparent)]
    Internal(#[from] anyhow::Error),
}

type Result<T> = std::result::Result<T, Error>;

#[derive(Clone, Copy, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Role {
    Administrator,
    Viewer,
}

impl Role {
    fn load(value: &str) -> Result<Self> {
        match value {
            "administrator" => Ok(Self::Administrator),
            "viewer" => Ok(Self::Viewer),
            _ => Err(anyhow!("unknown stored role").into()),
        }
    }

    pub fn permissions(self) -> &'static [&'static str] {
        match self {
            Self::Administrator => &[
                "session:read",
                "session:revoke",
                "password:change",
                "server:read",
                "setup:complete",
            ],
            Self::Viewer => &["session:read", "session:revoke", "server:read"],
        }
    }

    pub fn allows(self, capability: &str) -> bool {
        self.permissions().contains(&capability)
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Principal {
    pub username: String,
    pub role: Role,
    pub setup_complete: bool,
    pub discovery_sources: Option<Vec<String>>,
}

pub struct Auth {
    db: Mutex<Connection>,
}

impl Auth {
    pub fn new(db: Connection) -> Self {
        Self { db: Mutex::new(db) }
    }

    fn db(&self) -> Result<MutexGuard<'_, Connection>> {
        self.db
            .lock()
            .map_err(|_| anyhow!("database lock was poisoned").into())
    }

    pub fn ready(&self) -> Result<()> {
        self.db()?.query_row("SELECT 1", [], |_| Ok(()))?;
        Ok(())
    }

    pub fn setup_required(&self) -> Result<bool> {
        Ok(self
            .db()?
            .query_row(sql::SETUP_REQUIRED, [], |row| row.get(0))?)
    }

    pub fn issue_setup_token(&self) -> Result<String> {
        let token = random_token()?;
        self.audited("setup_token_issue", |tx| {
            let count = tx.execute(
                sql::ISSUE_SETUP_TOKEN,
                named_params! {":digest": sha(&token), ":expires_at": now() + SETUP_LIFETIME},
            )?;
            if count != 1 {
                return Err(Error::SetupComplete);
            }
            Ok(())
        })?;
        Ok(token)
    }

    pub fn validate_setup_token(&self, token: &str) -> Result<()> {
        let valid = valid_token(token)
            && self.db()?.query_row(
                sql::CHECK_SETUP_TOKEN,
                named_params! {":digest": sha(token), ":now": now()},
                |row| row.get::<_, bool>(0),
            )?;
        if !valid {
            return self.denied("administrator_setup", Error::InvalidCredentials);
        }
        Ok(())
    }

    pub fn create_administrator(&self, token: &str, username: &str, password: &str) -> Result<()> {
        if !valid_username(username) || !valid_password(password) {
            return self.denied("administrator_setup", Error::InvalidInput);
        }
        self.validate_setup_token(token)?;
        let hash = hash_password(password)?;
        self.audited("administrator_setup", |tx| {
            let count = tx.execute(
                sql::CONSUME_SETUP_TOKEN,
                named_params! {":digest": sha(token), ":now": now()},
            )?;
            if count != 1 {
                return Err(Error::InvalidCredentials);
            }
            tx.execute(sql::CREATE_ADMINISTRATOR, params![username, hash])?;
            Ok(())
        })
    }

    pub fn complete_setup(&self, token: &str, sources: Option<Vec<String>>) -> Result<()> {
        let sources = sources
            .map(|sources| serde_json::to_string(&sources))
            .transpose()
            .map_err(anyhow::Error::from)?;
        let count = self.db()?.execute(
            sql::COMPLETE_SETUP,
            named_params! {":discovery_sources": sources, ":role": "administrator", ":digest": sha(token)},
        )?;
        if count != 1 {
            return Err(Error::InvalidSession);
        }
        Ok(())
    }

    pub fn login(&self, username: &str, password: &str) -> Result<String> {
        if !valid_username(username) || password.len() > MAX_PASSWORD_BYTES {
            return self.denied("login", Error::InvalidCredentials);
        }
        let hash = self
            .db()?
            .query_row(sql::ADMINISTRATOR_PASSWORD_HASH, [username], |row| {
                row.get::<_, String>(0)
            })
            .optional()?;
        let Some(hash) = hash else {
            derive(password, &[0; 16])?;
            return self.denied("login", Error::InvalidCredentials);
        };
        if !verify(password, &hash)? {
            return self.denied("login", Error::InvalidCredentials);
        }

        let token = random_token()?;
        self.audited("login", |tx| {
            let now = now();
            let created = tx.execute(
                sql::CREATE_SESSION,
                named_params! {":digest": sha(&token), ":expires_at": now + SESSION_LIFETIME, ":password_hash": hash},
            )?;
            if created != 1 {
                return Err(Error::InvalidCredentials);
            }
            tx.execute(sql::DELETE_EXPIRED_SESSIONS, [now])?;
            Ok(())
        })?;
        Ok(token)
    }

    pub fn session(&self, token: &str) -> Result<Principal> {
        if !valid_token(token) {
            return Err(Error::InvalidSession);
        }
        let (username, role, setup_complete, sources) = self
            .db()?
            .query_row(sql::SESSION_PRINCIPAL, params![sha(token), now()], |row| {
                Ok((
                    row.get(0)?,
                    row.get::<_, String>(1)?,
                    row.get(2)?,
                    row.get::<_, Option<String>>(3)?,
                ))
            })
            .optional()?
            .ok_or(Error::InvalidSession)?;
        let discovery_sources = sources
            .as_deref()
            .map(serde_json::from_str)
            .transpose()
            .map_err(anyhow::Error::from)?;
        Ok(Principal {
            username,
            role: Role::load(&role)?,
            setup_complete,
            discovery_sources,
        })
    }

    pub fn logout(&self, token: &str) -> Result<()> {
        let result = self.audited("logout", |tx| {
            if tx.execute(sql::DELETE_SESSION, [sha(token)])? == 0 {
                return Err(Error::SessionGone);
            }
            Ok(())
        });
        match result {
            Err(Error::SessionGone) => Ok(()),
            result => result,
        }
    }

    pub fn change_password(&self, token: &str, current: &str, replacement: &str) -> Result<()> {
        let credentials = self
            .db()?
            .query_row(
                sql::SESSION_PASSWORD_HASH,
                params![sha(token), now()],
                |row| Ok((row.get::<_, String>(0)?, row.get::<_, String>(1)?)),
            )
            .optional()?;
        let Some((hash, role)) = credentials else {
            return self.denied("password_change", Error::InvalidSession);
        };
        if !Role::load(&role)?.allows("password:change") {
            return Err(Error::PermissionDenied);
        }
        if !valid_password(replacement) {
            return self.denied("password_change", Error::InvalidPassword);
        }
        if current.len() > MAX_PASSWORD_BYTES || !verify(current, &hash)? {
            return self.denied("password_change", Error::InvalidCredentials);
        }
        let replacement = hash_password(replacement)?;
        self.audited("password_change", |tx| {
            let updated = tx.execute(
                sql::CHANGE_ADMINISTRATOR_PASSWORD,
                named_params! {
                    ":new_hash": replacement, ":current_hash": hash, ":role": role,
                    ":digest": sha(token), ":now": now(),
                },
            )?;
            if updated != 1 {
                return Err(Error::InvalidSession);
            }
            tx.execute(sql::DELETE_ADMINISTRATOR_SESSIONS, [])?;
            Ok(())
        })
    }

    pub fn reset_password(&self, replacement: &str) -> Result<()> {
        if !valid_password(replacement) {
            return self.denied("password_reset", Error::InvalidPassword);
        }
        let replacement = hash_password(replacement)?;
        self.audited("password_reset", |tx| {
            if tx.execute(sql::UPDATE_ADMINISTRATOR_PASSWORD, [replacement])? != 1 {
                return Err(Error::SetupRequired);
            }
            tx.execute(sql::DELETE_ADMINISTRATOR_SESSIONS, [])?;
            Ok(())
        })
    }

    fn audited<T>(&self, action: &str, mutate: impl FnOnce(&Connection) -> Result<T>) -> Result<T> {
        let mut db = self.db()?;
        let tx = db.transaction_with_behavior(TransactionBehavior::Immediate)?;
        let result = mutate(&tx);
        let (outcome, reason) = match &result {
            Ok(_) => ("succeeded", None),
            Err(err) => match audit_reason(err) {
                Some(reason) => ("denied", Some(reason)),
                None => return result,
            },
        };
        tx.execute(
            sql::INSERT_AUTH_AUDIT_EVENT,
            params![action, outcome, reason],
        )?;
        tx.commit()?;
        result
    }

    fn denied<T>(&self, action: &str, error: Error) -> Result<T> {
        self.db()?.execute(
            sql::INSERT_AUTH_AUDIT_EVENT,
            params![action, "denied", audit_reason(&error)],
        )?;
        Err(error)
    }
}

fn audit_reason(error: &Error) -> Option<&'static str> {
    match error {
        Error::InvalidCredentials => Some("invalid_credentials"),
        Error::InvalidInput | Error::InvalidPassword => Some("invalid_input"),
        Error::InvalidSession => Some("invalid_session"),
        Error::SetupComplete => Some("setup_complete"),
        Error::SetupRequired => Some("setup_required"),
        _ => None,
    }
}

pub fn random_token() -> Result<String> {
    let mut bytes = [0; 16];
    getrandom::fill(&mut bytes).map_err(|error| anyhow!("obtain secure randomness: {error}"))?;
    Ok(data_encoding::BASE32_NOPAD.encode(&bytes))
}

fn sha(token: &str) -> Vec<u8> {
    Sha256::digest(token.as_bytes()).to_vec()
}

fn now() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs() as i64
}

fn valid_username(username: &str) -> bool {
    (3..=32).contains(&username.len())
        && username
            .bytes()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
}

fn valid_token(token: &str) -> bool {
    (26..=128).contains(&token.len())
}

fn valid_password(password: &str) -> bool {
    (12..=MAX_PASSWORD_BYTES).contains(&password.len())
}

fn derive(password: &str, salt: &[u8]) -> Result<[u8; 32]> {
    let mut out = [0; 32];
    let params =
        Params::new(19456, 2, 1, Some(out.len())).expect("valid fixed Argon2id parameters");
    Argon2::new(Algorithm::Argon2id, Version::V0x13, params)
        .hash_password_into(password.as_bytes(), salt, &mut out)
        .map_err(|error| anyhow!("derive Argon2id key: {error}"))?;
    Ok(out)
}

fn hash_password(password: &str) -> Result<String> {
    let mut salt = [0; 16];
    getrandom::fill(&mut salt).map_err(|error| anyhow!("obtain secure randomness: {error}"))?;
    Ok(format!(
        "{PHC_PREFIX}{}${}",
        STANDARD_NO_PAD.encode(salt),
        STANDARD_NO_PAD.encode(derive(password, &salt)?)
    ))
}

fn verify(password: &str, encoded: &str) -> Result<bool> {
    let Some((salt, hash)) = encoded
        .strip_prefix(PHC_PREFIX)
        .and_then(|fields| fields.split_once('$'))
    else {
        return Ok(false);
    };
    match (STANDARD_NO_PAD.decode(salt), STANDARD_NO_PAD.decode(hash)) {
        (Ok(salt), Ok(hash)) if salt.len() == 16 && hash.len() == 32 => {
            Ok(bool::from(derive(password, &salt)?.ct_eq(&hash)))
        }
        _ => Ok(false),
    }
}
