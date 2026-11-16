# qr-code-generator – AI agent guide

## Big picture first

This app is not home automation itself, but it runs on the same home cluster (server-01) and
uses the same GitOps release flow. **The cluster, all related repos and the deployment flow are
described in [home-automation/AGENTS.md](https://github.com/DanielKlt/home-automation/blob/main/AGENTS.md)**
(locally `../home-automation/AGENTS.md`). If your change alters the big picture, update that file too.

- A push to `main` builds `ghcr.io/danielklt/qr-code-generator:sha-<commit>` and CI commits the
  rendered manifests to `../home-automation/clusters/server-01/qr-code-generator/` (don't edit them
  by hand there). Flux applies them; the UI is on NodePort 30088.

See [README.md](README.md) for the app itself.
