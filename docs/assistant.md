# Optional assistant

Install a trusted Codex CLI with App Server support on the Linux host. OppsAi checks `/usr/local/bin/codex`, `/usr/bin/codex`, and the dashboard service's executable search path. Set `codexBinary` in `/etc/oppsai/config.json` to override the executable with an absolute path. Keep the binary and its parent directories under administrator control. Use a release that supports the App Server permission profile, such as Codex 0.172.0. Install your Linux distribution’s bubblewrap package and apply its AppArmor profile if unprivileged user namespaces are restricted. The dashboard needs outbound HTTPS to OpenAI and a reverse proxy that forwards NDJSON without buffering. [Linux sandbox prerequisites](https://learn.chatgpt.com/docs/sandboxing#prerequisites)

## Sign in with ChatGPT

For an eligible personal ChatGPT Plus or Pro account, enable device-code login in ChatGPT security settings. Open the OppsAi assistant and select **Sign in with ChatGPT**. Copy the one-time code, follow the link to `auth.openai.com`, and enter the code in your browser. OppsAi checks for completion every two seconds while sign-in is pending. Use **Check now** to check immediately or **Cancel** to end the request. A request expires after at most 15 minutes. [Codex authentication documentation](https://learn.chatgpt.com/docs/auth?surface=cli#login-on-headless-devices)

Codex stores your ChatGPT credentials in `codex-home/auth.json` beside the OppsAi database. That directory has mode `0700` and belongs to the dashboard service. Treat `auth.json` as a secret. OppsAi attempts to restore the ChatGPT connection on restart. **Disconnect** in Settings removes the stored credentials. Connecting with an API key also removes them. One account is active per OppsAi instance. [Codex App Server protocol](https://learn.chatgpt.com/docs/app-server#auth-endpoints)

## Connect an API key

Enter your OpenAI API key in the assistant. Codex keeps it in memory for the life of the connection. Reconnect after a service restart or provider disconnection. The first streamed turn checks upstream authorization and quota. The API reports `inferenceVerified` after a successful turn. The Track E acceptance harness supports real inference using `--live-key` on a disposable systemd host.

The assistant streams advisory responses and reads aggregated resource metrics through a typed diagnostic tool. Codex runs in a separate empty `codex-work` directory with a read-only permission profile and no command network access. OppsAi disables shell tools, connectors, agents, computer use and web search. The assistant has no OppsAi terminal or management-agent tools. Incident review sends bounded status for the selected service. Recovery runs separately with explicit approval or an opt-in per-unit policy and verifies the observed service state.
