use crate::auth::MAX_PASSWORD_BYTES;
use anyhow::{Result, bail, ensure};
use std::{
    io::{self, IsTerminal, Write},
    mem::MaybeUninit,
    sync::{
        Arc,
        atomic::{AtomicBool, Ordering},
    },
};

pub fn replacement_password() -> Result<String> {
    ensure!(
        io::stdin().is_terminal(),
        "reset-password requires an interactive terminal on stdin"
    );
    let cancelled = Arc::new(AtomicBool::new(false));
    for signal in [libc::SIGINT, libc::SIGTERM, libc::SIGHUP, libc::SIGTSTP] {
        signal_hook::flag::register(signal, cancelled.clone())?;
    }
    let _mode = HiddenInput::new()?;
    let password = read_line("New administrator password: ", &cancelled)?;
    let confirmation = read_line("Confirm new password: ", &cancelled)?;
    ensure!(password == confirmation, "passwords do not match");
    Ok(password)
}

struct HiddenInput(libc::termios);

impl HiddenInput {
    fn new() -> io::Result<Self> {
        let mut settings = MaybeUninit::uninit();
        // stdin is a terminal. The kernel initializes the termios record on success.
        if unsafe { libc::tcgetattr(libc::STDIN_FILENO, settings.as_mut_ptr()) } == -1 {
            return Err(io::Error::last_os_error());
        }
        let original = unsafe { settings.assume_init() };
        let mut hidden = original;
        hidden.c_lflag =
            (hidden.c_lflag & !(libc::ECHO | libc::ECHONL)) | libc::ICANON | libc::ISIG;
        hidden.c_iflag = (hidden.c_iflag & !(libc::IGNCR | libc::INLCR)) | libc::ICRNL;
        // Apply the initialized record and discard any typed-ahead input.
        if unsafe { libc::tcsetattr(libc::STDIN_FILENO, libc::TCSAFLUSH, &hidden) } == -1 {
            return Err(io::Error::last_os_error());
        }
        Ok(Self(original))
    }
}

impl Drop for HiddenInput {
    fn drop(&mut self) {
        // Restore the original record on every success, failure or caught signal.
        unsafe { libc::tcsetattr(libc::STDIN_FILENO, libc::TCSAFLUSH, &self.0) };
    }
}

fn read_line(prompt: &str, cancelled: &AtomicBool) -> Result<String> {
    let mut stderr = io::stderr().lock();
    write!(stderr, "{prompt}")?;
    stderr.flush()?;
    let result = read_hidden_line(cancelled);
    writeln!(stderr)?;
    result
}

fn read_hidden_line(cancelled: &AtomicBool) -> Result<String> {
    let mut descriptor = libc::pollfd {
        fd: libc::STDIN_FILENO,
        events: libc::POLLIN,
        revents: 0,
    };
    while !cancelled.load(Ordering::Relaxed) {
        // The initialized descriptor and line buffer remain valid for their syscalls.
        let ready = unsafe { libc::poll(&mut descriptor, 1, 100) };
        if ready < 0 {
            let err = io::Error::last_os_error();
            if err.kind() == io::ErrorKind::Interrupted {
                continue;
            }
            return Err(err.into());
        }
        if ready == 0 {
            continue;
        }
        ensure!(
            descriptor.revents & libc::POLLIN != 0,
            "terminal input ended"
        );
        let mut line = [0_u8; MAX_PASSWORD_BYTES + 2];
        let count = unsafe { libc::read(libc::STDIN_FILENO, line.as_mut_ptr().cast(), line.len()) };
        if count < 0 {
            let err = io::Error::last_os_error();
            if err.kind() == io::ErrorKind::Interrupted {
                continue;
            }
            return Err(err.into());
        }
        let count = count as usize;
        let result = match line[..count].strip_suffix(b"\n") {
            Some(bytes) if bytes.len() <= MAX_PASSWORD_BYTES => {
                String::from_utf8(bytes.to_vec()).map_err(Into::into)
            }
            _ => Err(crate::auth::Error::InvalidPassword.into()),
        };
        line.fill(0);
        return result;
    }
    bail!("password reset interrupted")
}
