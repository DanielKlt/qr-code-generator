# qr-code-generator

QR codes with a call to action: **SCAN ME**, **WATCH ME**, **LISTEN**, **FOLLOW ME**, … as a frame,
speech bubble or centre badge, plus centre icons (play, heart, star, Wi-Fi, music, link) or your own
logo. Colours, rounded or dotted modules, PNG and SVG.

One static Go binary: web UI + HTTP API (`serve`) and a CLI (`generate`). Runs in the home cluster at
**http://&lt;server-ip&gt;:30088**.

## Overlays

| Preset (`overlay=`) | Label | Frame | Icon |
|---|---|---|---|
| `scan-me` | SCAN ME | bottom | – |
| `watch-me` | WATCH ME | bottom | play |
| `listen` | LISTEN | bottom | music |
| `follow-me` | FOLLOW ME | bubble | heart |
| `rate-us` | RATE US | bubble | star |
| `wifi` | JOIN WIFI | bottom | wifi |
| `menu` | MENU | top | – |
| `open-link` | OPEN LINK | bottom | link |

A preset only fills in `label`, `frame` and `icon` that you don't set yourself, so
`overlay=watch-me&label=TRAILER` keeps the frame and play icon with your own text.

Frames: `none`, `bottom` (code in a coloured frame, label below), `top`, `bubble` (label in a pill
with an arrow), `badge` (label on a plate in the middle of the code).

Anything covering the centre (icon, logo, badge) switches error correction to `H`, which restores up to
30 % of the code. Every preset × style combination is checked by a test that decodes the rendered PNG.

## HTTP API

`GET /api/qr` with query parameters, or `POST /api/qr` with a form (multipart for a logo).

| Parameter | Default | |
|---|---|---|
| `data` | – | Text or URL, max 2048 bytes (required) |
| `format` | `png` | `png` or `svg` |
| `size` | `512` | Width of the code incl. quiet zone in px (128–2048); frames add to it |
| `margin` | `4` | Quiet zone in modules (0–16) |
| `level` | `M` | Error correction `L`, `M`, `Q`, `H` |
| `overlay` | – | Preset, see above |
| `label`, `frame`, `icon` | from preset | Max 32 characters for the label |
| `style` | `square` | `square`, `rounded`, `dots` |
| `fg`, `bg` | `#000000`, `#ffffff` | `bg=transparent` for a transparent PNG/SVG |
| `frame_color` | `fg` | Frame, banner and icon colour |
| `text_color` | `bg` | Label colour |
| `logo` | – | POST only: PNG/JPEG/GIF up to 2 MB, replaces the icon |
| `download` | – | Any value adds `Content-Disposition: attachment` |

```sh
curl -o qr.png 'http://<server-ip>:30088/api/qr?data=https://youtu.be/xyz&overlay=watch-me&fg=%23c00000'
curl -o qr.svg -F data=https://example.com -F overlay=scan-me -F format=svg -F logo=@logo.png http://<server-ip>:30088/api/qr
```

Errors are `400 {"error": "..."}`. `GET /api/options` lists presets, frames, icons and limits;
`/healthz` and `/readyz` for probes.

SVGs contain only paths and (re-encoded) PNG images: labels are converted to glyph outlines, so no
fonts are needed and no user text ends up in the file.

## CLI

```sh
make build
bin/qr-code-generator generate --data https://example.com --overlay scan-me -o qr.png
bin/qr-code-generator generate --data https://youtu.be/xyz --overlay watch-me --style rounded --fg '#c00000' -o qr.svg
bin/qr-code-generator generate --data 'WIFI:T:WPA;S:home;P:secret;;' --overlay wifi --logo logo.png -o wifi.png
bin/qr-code-generator generate -h   # all flags
```

`-o` ending in `.svg` writes SVG; without `-o` the PNG goes to stdout. Or with Docker:
`docker run --rm ghcr.io/danielklt/qr-code-generator generate --data hi --overlay scan-me > qr.png`.

## Deployment

`deploy/` (namespace `home-system`): a Deployment (distroless, non-root, read-only root filesystem,
no service account token) and a `NodePort` Service on **30088**. No Secrets or config needed, except
the existing `ghcr-pull` image pull Secret.

## Release pipeline

`.github/workflows/release.yml` runs on every push to `main`:

1. `make test` and `make test-e2e`
2. builds `ghcr.io/danielklt/qr-code-generator:sha-<commit>` (and `:latest`) for linux/amd64
3. renders `deploy/` for that tag and commits `install.yaml` + `kustomization.yaml` to
   `DanielKlt/home-automation` under `clusters/server-01/qr-code-generator/`. Flux applies it.

One-time setup:

- **GitOps access:** `~/workspace/snippets/set-gitops-credentials.sh` copies the GitHub App credentials Flux uses into
  this repo's Actions and Dependabot settings (`GITOPS_APP_ID` variable, `GITOPS_APP_PRIVATE_KEY`
  secret). The app needs *Contents: read & write* on `home-automation` and must be installed on it.
- **Image pulls:** uses the existing `ghcr-pull` Secret in `home-system`. The token in it must be able to
  read this package too (or make the package public).

## Dependency updates

Dependabot (`.github/dependabot.yml`) opens PRs every weekday (Mon-Fri, 06:00) for Go modules
(minor/patch grouped), GitHub Actions and the Docker base images. The `dependabot-merge` job in
`.github/workflows/test.yml` squash-merges every update, majors included, once `test` and `e2e` have
passed on exactly that commit. The merge triggers the release workflow, so updates are deployed
automatically.

The merge uses the release workflow's GitHub App (a push with `GITHUB_TOKEN` would not start the
release): install the app on this repo too with *Contents*, *Pull requests* and *Workflows: read &
write*. Without *Workflows*, GitHub refuses to merge GitHub Actions updates, since they change files in
`.github/workflows/`.
`~/workspace/snippets/set-gitops-credentials.sh` also stores the key as a Dependabot secret, because workflows started
by Dependabot only see Dependabot secrets.

## Tests

- `make test`: gofmt, go vet, unit tests with the race detector. Renders every preset, frame, style,
  icon and colour combination and decodes it with a QR reader (gozxing); checks SVG output, validation,
  the HTTP API (limits, logo upload, security headers) and the CLI.
- `make test-e2e`: builds the image, deploys `dist/install.yaml` (exactly what goes to the GitOps repo)
  to a kind cluster and calls the UI and API through the Service. Needs docker, kind and kubectl.

## Development

```sh
make run      # http://localhost:8080
make test
make build-installer IMG=ghcr.io/danielklt/qr-code-generator:dev   # render dist/install.yaml
```
