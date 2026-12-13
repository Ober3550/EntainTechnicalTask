## Entain BE Technical Test

This test has been designed to demonstrate your ability and understanding of technologies commonly used at Entain.

Please treat the services provided as if they would live in a real-world environment.

### Directory Structure

- `api`: A basic REST gateway, forwarding requests onto service(s).
- `racing`: A very bare-bones racing service.
- `sports`: A sports events service, implementing a similar API to racing.

```
entain/
├─ api/
│  ├─ proto/
│  ├─ main.go
├─ racing/
│  ├─ db/
│  ├─ proto/
│  ├─ service/
│  ├─ main.go
├─ sports/
│  ├─ db/
│  ├─ proto/
│  ├─ service/
│  ├─ main.go
├─ README.md
```

### Getting Started

1. Install Go (latest).

```bash
brew install go
```

... or [see here](https://golang.org/doc/install).

2. In a terminal window, start our racing service...

```bash
cd ./racing

go build && ./racing
➜ INFO[0000] gRPC server listening on: localhost:9000
```

3. In another terminal window, start our sports service...

```bash
cd ./sports

go build && ./sports
➜ INFO[0000] gRPC server listening on: localhost:9001
```

4. In another terminal window, start our api service...

```bash
cd ./api

go build && ./api
➜ INFO[0000] API server listening on: localhost:8000
```

5. Make a request for races...

```bash
curl -X "POST" "http://localhost:8000/v1/list-races" \
     -H 'Content-Type: application/json' \
     -d '{}' | jq
```

... or fetch a single race by its ID ([AIP-131](https://google.aip.dev/131)). The ID is required and is part of the URL path:

```bash
curl "http://localhost:8000/v1/races/1"
```

5. Install `protoc`

```bash
curl -X "POST" "http://localhost:8000/v1/list-races" \
     -H 'Content-Type: application/json' \
     -d '{
  "filter": "(meeting_id = 1 OR meeting_id = 3) AND visible = true",
  "order_by": "advertised_start_time desc"
}' | jq
```

Filterable and sortable fields are `id`, `meeting_id`, `name`, `number`, `visible` and `advertised_start_time`. Filters support `AND`, `OR`, `NOT` (or `-`), `=`, `!=`, `<`, `<=`, `>` and `>=`. Note that AIP-160 binds `OR` tighter than `AND`, so `a AND b OR c` means `a AND (b OR c)`. Timestamps are RFC 3339 strings, e.g. `advertised_start_time > \"2026-12-11T00:00:00Z\"` (escaped inside the JSON string). `order_by` is a comma-separated list of fields, each optionally followed by `asc` (default) or `desc`. An invalid `filter` or `order_by` returns `400 INVALID_ARGUMENT`.

... or fetch a single race by its ID.

```bash
curl -X "POST" "http://localhost:8000/v1/get-race" \
     -H 'Content-Type: application/json' \
     -d $'{
  "id": 66
}' | jq
```

... or for sports events, optionally filtered by sport and ordered by start time.

```bash
curl -X "POST" "http://localhost:8000/v1/list-events" \
     -H 'Content-Type: application/json' \
     -d $'{
  "filter": { "sports": ["Soccer", "Tennis"], "visible": true },
  "order_by": { "advertised_start_time": "asc" }
}' | jq
```

6. Install `protoc`

```bash
brew install protobuf

# Install go plugins for generate command (versions match the go.mod files)
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-grpc-gateway@v2.34.0
go install go.einride.tech/aip/cmd/protoc-gen-go-aip@v0.87.0

# Add go bin to .bashrc or .zshrc PATH for protoc
export PATH="$PATH:$(go env GOPATH)/bin"
```

... or [see here](https://grpc.io/docs/protoc-installation/).

7. Regenerate proto bindings

Generate all sets of bindings from top level with 1 command

```bash
go -C racing generate ./... && go -C sports generate ./... && go -C api generate ./...
```

> Each service has its own proto, and the `api` keeps a copy of each with the `google.api.http`
> annotations that define its REST routes. When changing a service proto, update the matching copy in
> `api/proto/` too (keeping its annotations), then regenerate both.

### Changes/Updates Required

- We'd like to see you push this repository up to **GitHub/Gitlab/Bitbucket** and lodge a **Pull/Merge Request for each** of the below tasks.
- This means, we'd end up with **5x PR's** in total. **Each PR should target the previous**, so they build on one-another.
- Alternatively you can merge each PR/MR after each other into master.
- This will allow us to review your changes as well as we possibly can.
- As your code will be reviewed by multiple people, it's preferred if the repository is **publicly accessible**.
- If making the repository public is not possible; you may choose to create a separate account or ask us for multiple email addresses which you can then add as viewers.

... and now to the test! Please complete the following tasks.

1. Add another filter to the existing RPC, so we can call `ListRaces` asking for races that are visible only.
   > We'd like to continue to be able to fetch all races regardless of their visibility, so try naming your filter as logically as possible. https://cloud.google.com/apis/design/standard_methods#list
2. We'd like to see the races returned, ordered by their `advertised_start_time`
   > Bonus points if you allow the consumer to specify an ORDER/SORT-BY they might be after.
3. Our races require a new `status` field that is derived based on their `advertised_start_time`'s. The status is simply, `OPEN` or `CLOSED`. All races that have an `advertised_start_time` in the past should reflect `CLOSED`.
   > There's a number of ways this could be implemented. Just have a go!
4. Introduce a new RPC, that allows us to fetch a single race by its ID.
   > This link here might help you on your way: https://cloud.google.com/apis/design/standard_methods#get
5. Create a `sports` service that for sake of simplicity, implements a similar API to racing. This sports API can be called `ListEvents`. We'll leave it up to you to determine what you might think a sports event is made up off, but it should at minimum have an `id`, a `name` and an `advertised_start_time`.

> Note: this should be a separate service, not bolted onto the existing racing service. At an extremely high-level, the diagram below attempts to provide a visual representation showing the separation of services needed and flow of requests.
>
> ![](example.png)

**Don't forget:**

> Document and comment! Please make sure your work is appropriately documented/commented, so fellow developers know whats going on.

### Good Reading

- [Protocol Buffers](https://developers.google.com/protocol-buffers)
- [Google API Design](https://cloud.google.com/apis/design)
- [Go Modules](https://golang.org/ref/mod)
- [Ubers Go Style Guide](https://github.com/uber-go/guide/blob/2910ce2e11d0e0cba2cece2c60ae45e3a984ffe5/style.md)

### Removing a File From Git History

If a file that shouldn't be in the repo gets committed (e.g. a generated database such as `racing/db/racing.db`, a binary, or a secret), deleting it in a new commit still leaves it in every earlier commit. [`git filter-repo`](https://github.com/newren/git-filter-repo) rewrites history to remove it completely.

> ⚠️ This rewrites history: every affected commit gets a new ID, so open PRs will show the rewritten commits and anyone with a clone has to re-sync. If the file is just unwanted (not sensitive), it's usually simpler to `git rm --cached <file>`, add it to `.gitignore`, and commit.

1. Install it, and start from a clean working tree (`git status` shows nothing to commit).

```bash
brew install git-filter-repo
```

2. Back up the repo and the file itself, since the rewrite deletes it from disk.

```bash
git bundle create ../repo-backup.bundle --all
cp racing/db/racing.db ../racing.db.bak
```

3. Remove the file from the history of the branches you name. Listing branches with `--refs` leaves other refs, and the `origin` remote, untouched. Without `--refs` it rewrites every ref and removes `origin`.

```bash
git filter-repo --force --path racing/db/racing.db --invert-paths \
  --refs main list-races order-races race-status get-race sports-service
```

> Commits that *only* changed that file become empty and are dropped.

4. Verify that no commit on those branches still touches the file.

```bash
git log --oneline sports-service -- racing/db/racing.db   # should print nothing
```

5. Restore the local copy, stop it being re-added, and force-push the rewritten branches. `--force-with-lease` refuses to overwrite a branch someone else has pushed to since your last fetch.

```bash
cp ../racing.db.bak racing/db/racing.db
echo "racing/db/racing.db" >> .gitignore   # then commit .gitignore

git push --force-with-lease origin main list-races order-races race-status get-race sports-service
```

To undo the rewrite locally before pushing, fetch the old branches back from the backup, e.g. `git fetch ../repo-backup.bundle 'refs/heads/*:refs/heads/*' --update-head-ok --force`.

> If the file contained a secret, treat the secret as leaked and rotate it. Rewriting history doesn't remove copies that were already pushed, cloned or cached.
