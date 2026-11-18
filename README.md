# solidtime-mcp

An MCP server that lets Claude Code work with a self-hosted [Solidtime](https://www.solidtime.io) instance on your behalf. You sign in through your browser, so Claude acts with your own Solidtime permissions and never sees a token.

## Requirements

- Go 1.27 or later
- Claude Code
- Network access to your Solidtime instance
- The Solidtime URL and OAuth client ID (ask an admin, or see [Server setup](#server-setup-once-per-instance))

## Install

```sh
GOPRIVATE=github.com/TandemCreativeDev go install github.com/TandemCreativeDev/solidtime-mcp@latest
```

This puts the `solidtime-mcp` binary in `$(go env GOPATH)/bin`; add that directory to your `PATH`, or use the full path in the commands below. `GOPRIVATE` is only needed while the repository is private.

If the install fails with `could not read Username for 'https://github.com'`, Go is fetching over HTTPS while your GitHub access is over SSH. Tell git to use SSH for GitHub, then retry:

```sh
git config --global url."git@github.com:".insteadOf "https://github.com/"
```

## Sign in

```sh
solidtime-mcp login -url https://solidtime.example.com -client-id <client-id>
```

Your browser opens on the Solidtime sign-in page. Once you approve, the tokens are saved to your system keychain and refreshed automatically. Run the command again if a refresh ever fails or you want to switch account.

Sign-in listens on `127.0.0.1:8766`, so that port must be free.

## Add to Claude Code

```sh
claude mcp add --scope user solidtime -- "$(go env GOPATH)/bin/solidtime-mcp"
```

Restart Claude Code, then check with `claude mcp list`. Ask Claude something like "who am I signed in as on Solidtime?" to confirm it works.

## Tools

| Tool | Does |
| --- | --- |
| `solidtime_read` | `GET` any endpoint under `/api/v1` |
| `solidtime_write` | `POST`, `PUT`, `PATCH` or `DELETE` any endpoint under `/api/v1` |

Reads and writes are separate tools so you can allow reads in Claude Code and still be asked before anything changes.

## Server setup (once per instance)

An admin registers a public OAuth client on the Solidtime host:

```sh
php artisan passport:client --public --name=solidtime-mcp --redirect_uri=http://127.0.0.1:8766/callback
```

With Docker, run it inside the app container (`docker exec -it <app-container> php artisan ...`). The command asks whether to enable the device authorization flow; either answer works, since this tool does not use it. Share the printed client ID with your team; it is not a secret, and everyone uses the same one.

## Build from source

```sh
git clone git@github.com:TandemCreativeDev/solidtime-mcp.git
cd solidtime-mcp
go build -o solidtime-mcp .
```
