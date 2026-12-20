# Hivemind Local Instructions

Hivemind is a collaborative knowledge base for Discord guilds.

## Development Environment

- The default local workflow is Tilt. Kubernetes development uses a per-user namespace named `hivemind-<username>`.
- Use `make test` for the full Go test suite. Use `make proto` and `make assets` after changing protobufs or frontend assets.
- The local services expose server gRPC on `4153`, server metrics on `4163`, web HTTP on `8080`, and PostgreSQL on `5432`.

### Database Access

The Tilt Kubernetes workflow runs PostgreSQL in a Kubernetes pod, not a Docker container.

```bash
kubectl get pods -n hivemind-<username>
kubectl exec -it -n hivemind-<username> postgres-0 -- psql -U postgres -d hivemind
```

Do not use `docker exec hivemind-postgres`; that container does not exist in the Tilt/Kubernetes setup.

### PostgreSQL Intervals

When passing a Go `time.Duration` to a PostgreSQL interval parameter, convert it to seconds first. Passing the nanosecond value directly causes PostgreSQL range errors.

### Access Paths

- Production is reached at `https://hivemind.dontberu.de` through the Traefik `IngressRoute hivemind` in namespace `hivemind`. There is no `*.local.rothwell.us` hostname for this service, so a failing lookup for one is a wrong name, not an outage.
- Development has no ingress or route. Use the Tilt port-forwards declared in `Tiltfile`: gRPC on `localhost:4153`, web UI on `localhost:8081` (local 8081 avoids daisybot's 8080).
- To probe a specific namespace, `kubectl -n <namespace> port-forward svc/hivemind-server <local-port>:4153` with a port other than `4153`, which Tilt already holds for the development server.

## Production Database (cluster)

- Production runs in namespace `hivemind` (dev runs in `hivemind-<user>`). The database is a single-replica Deployment named `postgres` using the custom `registry.local.rothwell.us/postgres-gembed` image (pgvector + pggembed); it is gitops-managed (`argocd.argoproj.io/tracking-id`). Resources in that namespace without the tracking annotation are manual experiments, not prod.
- The server connects via service `postgres`; credentials come from the `postgres-secret` Secret via envFrom.
- Data lives on a Longhorn PVC mounted at `/var/lib/postgresql` (never a `subPath` of it).

## Guild Isolation

- Keep every guild-scoped read narrowed in one place. gRPC handlers call
  `resolveReadScope` (`server/internal/grpc/handlers/scope.go`) and pass the returned
  `memberDiscordID` to repositories, which join `guild_members` when it is set.
- Call `scope.requireGuild("<Service>.<Method>", req.GuildId)` on RPCs that list or
  search content. Bots and service tokens have no membership to scope them, so such a
  request without a guild would read every guild's rows; refusing with `InvalidArgument`
  is the intended behaviour. `daisybot` already always sends `guild_id`.
- An empty Discord user id means "no membership join" only for `admin`. Do not add a
  path where an unresolved identity reads unfiltered: a caller with no `discord_users`
  row is refused with `PermissionDenied`, and a failed lookup with `Internal`.
- The bot refuses interactions that arrive without `i.GuildID` before dispatching to any
  handler (`bot/internal/bot/handlers/handlers.go`).
