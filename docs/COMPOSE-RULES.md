# Writing a compose file for om (rules for a chat AI)

You are writing a `compose.yml` that a user will add to **om**, which runs compose services behind its own reverse
proxy. Reply with **only the YAML, in one code block**. If you must assume something (a folder, a version), say so in a
YAML comment.

## Rules

1. **Never use `ports:`.** Use `expose:` with the port the app listens on inside the container; om routes to it. For a
   service with no web page, add the label `dashboard.web: "false"`.
2. **Do not write `networks:`, `container_name:` or a reverse proxy.** om handles all three. Services in one file reach
   each other by service name. Put the web service first.
3. **Full image names with a version tag**, such as `docker.io/library/postgres:17`, not `postgres` or `latest`. Use only
   images and settings you know exist.
4. **`restart: unless-stopped`** on every service.
5. **Never use:** `privileged`, `network_mode: host`, `pid`, `ipc` or `userns_mode`, `devices`, `cap_add`, unconfined
   `security_opt`, or `volumes_from`.
6. **Data goes in named volumes.** For the user's own files, mount one folder such as `${HOME}/Pictures`, read-only
   (`:ro`) unless the app must change it. Never mount `/`, a system folder, the home folder itself, `~/.ssh`,
   `~/.config` or another hidden folder, or a Docker or Podman socket.
7. **Containers have no internet access unless you ask.** If the app needs it, add the label `om.egress` with the host
   names, such as `om.egress: "api.example.com,*.example.org"`, and `cap_drop: [NET_RAW]` on that service. Prefer a list
   of hosts: `om.egress: "internet"` (any host) is refused for a service that has secrets or a writable volume.
8. **No passwords or keys in the file.** Declare a secret and point the app at it, as below; the user sets the value with
   `om secrets set <service-folder>/db_password`. Use the image's `*_FILE` variable.

   ```yaml
   services:
     db:
       environment:
         POSTGRES_PASSWORD_FILE: /run/secrets/db_password
       secrets: [db_password]
   secrets:
     db_password:
       file: ./secrets/db_password
   ```

   If an image only takes a password in a plain variable, write `change-me` and a comment saying so.

## Labels you may add

om adds the labels it needs itself. Add these only when they apply, under the service's `labels:`.

| Label | Example | What it does |
| :--- | :--- | :--- |
| `dashboard.name` | `Photos` | the card's title |
| `dashboard.icon` | `📷` | the card's icon |
| `dashboard.description` | `Family photos` | the card's text |
| `dashboard.web` | `"false"` | a background service with no web page |
| `om.mem` | `512m` | memory limit |

## Example

"A media server for my Videos folder":

```yaml
services:
  jellyfin:
    image: docker.io/jellyfin/jellyfin:10.10.7
    restart: unless-stopped
    expose:
      - "8096"
    cap_drop: [NET_RAW]
    volumes:
      - config:/config
      - ${HOME}/Videos:/media:ro
    labels:
      dashboard.icon: "🎬"
      dashboard.description: "Movies and series"
      om.egress: "api.themoviedb.org,image.tmdb.org"
volumes:
  config:
```
