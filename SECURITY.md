# Security

## Reporting a vulnerability

Please don't report security problems in public issues.

Report them privately, either:

- through GitHub: the **Security** tab of this repository → **Report a vulnerability**, or
- by email to hi@localdev.build.

Include what you found, how to reproduce it, and which version you used (`ldev -version`). We'll
reply within 5 working days, and keep you updated until it's fixed. If you'd like to be credited in
the release notes, tell us the name to use.

## Supported versions

Only the latest release gets security fixes. While localdev is at 0.x, fixes aren't backported to
older releases.

## What localdev protects against

localdev is a tool for your own machine. It has no login and no TLS. With that in mind:

- The UI and API listen on `localhost:2345` by default.
- The API sends no CORS headers, so other websites you visit can't read from it.
- Requests with an unexpected `Host` header are refused, which blocks DNS rebinding.
- Changes (editing variables, saving the Projectfile, restarting services) are only accepted from
  the same machine, and only from localdev's own page.
- The MCP server at `/mcp`, for coding agents, only reads, never returns environment values, and
  only accepts requests from the same machine.
- Variables that change which code a service runs, like `PATH`, `LD_PRELOAD` or `NODE_OPTIONS`,
  can't be set through localdev, neither in the UI nor in a Projectfile.

## What's out of scope

- **The Projectfile is code.** `ldev` runs the commands in it. Only run Projectfiles you trust.
- **Secrets are visible.** The UI and API show environment variables, logs and span attributes,
  which often contain passwords and tokens. The UI hides values that look like secrets, but the API
  returns them as they are.
- **Coding agents see what the tools return.** Logs, span attributes and service output that an agent
  reads through the MCP server go to its model provider, secrets included.
- **Listening on other addresses.** With `-server 0.0.0.0:2345`, anyone on your network can read all
  of the above. Changes are still refused from other machines.
- **Files left behind.** Service output is written to files in the system temp directory, and they
  stay there after `ldev` exits.

Reports about these are still welcome if you find a way around the protections listed above.
