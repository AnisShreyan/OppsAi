# Installation

The verified development path is a local source build. Follow the [README](../README.md) and [development guide](DEVELOPMENT.md). Start the binary as an unprivileged user from a directory you own. The default data directory is created automatically.

The example systemd unit requires an existing dedicated `opps-ai` user and group, a verified binary at `/usr/local/bin/opps`, and private state in `/var/lib/opps-ai`. Run the setup command as that service user against the same directory. The installer, updater and uninstaller scripts exit without changes pending signed artifacts and distribution testing.
