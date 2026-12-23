# Security model and reporting

## Trust model

The Go orchestrator is the single authority over local state. The deployment
assumes:

- A **trusted local user** controls the machine and the repository.
- **Agent output is untrusted.** Workers, planners and attached agents can
  propose and execute inside their worktree, but they cannot create authority,
  edit `state.json` directly or declare their own work complete.
- **Worktree isolation is source isolation, not process containment.** A worker
  runs as the local OS user with access to the filesystem and network. The
  orchestrator is not a sandbox; use OS-level isolation if you need it.
- The local attachment socket is private to the user (`0700` directory), and
  admission uses bounded one-use invitations.
- Remote access is off by default and, when enabled, must be authenticated.

## Out of scope

- Protecting against a malicious local user with the same OS account.
- Multi-tenant or public hosted operation.
- Model-level prompt injection: retrieved or agent-provided text is treated as
  data, never as instructions, but no harness can fully sandbox a model's
  judgment. Permissions and validation are the deterministic controls.

## Reporting a vulnerability

Do not open a public issue for a suspected vulnerability. Report it privately to
the repository owner (EY, `eyungemmanuel@gmail.com`) with a description, affected
revision and reproduction steps. You will get an acknowledgement and a decision
on disclosure.

## Operational guidance

- Never paste credentials into agent prompts, issues or chats.
- Keep `state.json`, ledgers and backups private (`0600` files, `0700` directories).
- Review evidence before merging; nothing merges automatically.
