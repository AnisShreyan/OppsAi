# AI integration

The initial application does not start a model runtime or store AI credentials. Phase 10 should prototype a provider-independent integration with the documented Codex App Server. Pin and verify the runtime version, supported transport, account flows, credentials storage, and relevant terms before enabling authentication. Keep provider credentials outside application prompts and use on-demand subprocesses with cancellation and bounded output. [Codex App Server](https://learn.chatgpt.com/docs/app-server)

Define permissions and approval records before exposing infrastructure tools. Use an explicit context budget and record tool events and approvals without storing secrets. Pin the MCP specification and SDK version when implementing tools. [Model Context Protocol](https://modelcontextprotocol.io/docs/getting-started/intro)
