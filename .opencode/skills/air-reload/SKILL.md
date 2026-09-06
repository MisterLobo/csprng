# Air Live Reload Skill

## Purpose

Configure and use Air for live reloading during Go development.

## Files

- `.air.toml` — production config
- `.air.debug.toml` — debug config (with Delve)

## Quick start

cd apps/core
air -c .air.toml

For debug mode:
air -c .air.debug.toml

## Common commands

air build # just build
air run # build and run
air -c <config> # use specific config

## Config keys (from air_example.toml)

- root — project root (default .)
- tmp_dir — temp build directory (default tmp/)
- build — build command and args
- run — run command and args
- bin — output binary name
- log — log file location
- color — colored output settings
- env — environment variables
- delay — rebuild delay after changes
- exclude_dir — dirs to ignore
- include_ext — file extensions to watch
- exclude_file — specific files to ignore
- exclude_unchanged — skip unchanged files
- include_regex — regex for included files
- exclude_regex — regex for excluded files

## Debug mode (.air.debug.toml)

Uses Delve headless instead of running binary directly:
dlv exec --headless --listen=:8999 --accept-multiclient ./tmp/main

## Air with Go workspace

If using go.work, set GOFLAGS=-workdir=off in the run section

## Troubleshooting

- "air: command not found" — install: go install github.com/air-verse/air@latest
- "too many open files" — increase ulimit: ulimit -n 10240
- Build fails silently — check log file specified in config
