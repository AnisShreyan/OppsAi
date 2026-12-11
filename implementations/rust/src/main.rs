mod api;
mod auth;
mod config;
mod database;
mod inventory;
mod terminal;

use anyhow::{Result, bail};
use std::env;

const VERSION: &str = env!("CARGO_PKG_VERSION");

fn main() {
    if let Err(error) = run() {
        eprintln!(
            "{}",
            serde_json::json!({"level":"ERROR", "msg":error.to_string()})
        );
        std::process::exit(1);
    }
}

fn run() -> Result<()> {
    let args: Vec<_> = env::args().skip(1).collect();
    let [command] = args.as_slice() else {
        bail!("usage: opps {{serve|setup|reset-password|version}}");
    };
    match command.as_str() {
        "version" => {
            println!("{VERSION}");
            return Ok(());
        }
        "serve" | "setup" | "reset-password" => {}
        _ => bail!("unsupported command {command:?} (use serve, setup, reset-password or version)"),
    }
    // Both calls operate on this process. Set its file mask before starting any worker threads.
    unsafe {
        if libc::geteuid() == 0 {
            bail!("run Opps AI as an unprivileged user");
        }
        libc::umask(0o077);
    }
    let settings = config::Config::load()?;
    let store = auth::Auth::new(database::open(&settings.data_dir)?);
    match command.as_str() {
        "setup" => println!("{}", store.issue_setup_token()?),
        "reset-password" => {
            if store.setup_required()? {
                return Err(auth::Error::SetupRequired.into());
            }
            let password = terminal::replacement_password()?;
            store.reset_password(&password)?;
            println!("Administrator password updated. All sessions revoked.");
        }
        "serve" => tokio::runtime::Builder::new_multi_thread()
            .enable_all()
            .build()?
            .block_on(api::serve(settings, store))?,
        _ => unreachable!(),
    }
    Ok(())
}
