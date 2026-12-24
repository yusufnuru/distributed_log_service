# Distributed Log Service

A distributed, append-only commit log written in Go, built step by step while working through
*Distributed Services with Go* (Travis Jeffery). The goal is to understand how systems such as
Kafka store data underneath, not only to produce working code.

> **Status:** work in progress. The HTTP server currently runs on an in-memory log. The
> persistent log (`internal/log`) is being built from the bottom up: the store and index are
> done, and the segment and log come next.

## What is a log?

A log is an **append-only, ordered sequence of records**. Each record gets an **offset**,
which is its position in the sequence (0, 1, 2, …). Records are never edited or removed one
by one, so every reader sees the same data in the same order. Databases (write-ahead logs),
consensus protocols such as Raft, and message brokers such as Kafka are all built on this idea.

## Architecture

```
Log                      the whole log; manages a list of segments
 └── Segment (many)      one chunk of the log; pairs a store with an index
      ├── Store          file of raw record bytes          (<baseOffset>.store)
      └── Index          file mapping offset → position    (<baseOffset>.index)
```

| Component | Status | Responsibility |
|---|---|---|
| `store` | ✅ done | Append-only file. Each record is framed as `[8-byte length][data]`, buffered with `bufio`. |
| `index` | ✅ done | Memory-mapped file of fixed 12-byte entries: `[4-byte relative offset][8-byte store position]`. |
| `segment` | ⏳ next | Joins one store and one index, and converts absolute offsets to relative ones. |
| `log` | ⏳ planned | Manages segments, rolls over to a new segment when one is full, and locks for concurrency. |

### Key ideas

- **Offset vs. position.** The *offset* is a record's number. The *position* is the byte where
  the record starts in the store file. The index maps one to the other.
- **Fixed-width index entries.** Entry `N` always starts at byte `N × 12`, so a lookup takes
  constant time no matter how big the log gets.
- **Relative offsets.** The index stores offsets relative to the segment's base offset, so a
  `uint32` (4 bytes) is enough instead of a `uint64`.
- **mmap.** The index file is grown to `MaxIndexBytes` and memory-mapped, so reads and writes
  are plain slice operations. On `Close` it is synced and truncated back to its real size, so
  the next start can recover the entry count from the file length.
- **The store is the source of truth.** The index is derived data and can be rebuilt from the
  store.

### Reading record 1005

```
Log.Read(1005)
 → find the segment where baseOffset ≤ 1005 < nextOffset   (say, base 1000)
 → Index.Read(1005 − 1000 = 5)  → byte position in the store
 → Store.Read(position)         → raw bytes → Record
```

## Project layout

```
api/v1/            Protobuf definition of Record, and the generated Go code
cmd/server/        Entry point that starts the HTTP server on :8080
internal/server/   HTTP handlers and the in-memory log
internal/log/      Persistent log: store, index, config (segment and log to come)
```

## Getting started

### Requirements

- Go 1.27+
- `protoc` with `protoc-gen-go`, only needed to regenerate the protobuf code

### Run the server

```sh
go run ./cmd/server
```

### Produce a record

`value` is a byte array, so it is sent base64-encoded (`aGVsbG8=` is `hello`):

```sh
curl -X POST localhost:8080 -d '{"record": {"value": "aGVsbG8="}}'
# {"offset":0}
```

### Consume a record

```sh
curl -X GET localhost:8080 -d '{"offset": 0}'
# {"record":{"value":"aGVsbG8=","offset":0}}
```

Reading an offset that doesn't exist returns `404 offset not found`.

## Development

```sh
make test       # go test -race ./...
make compile    # regenerate the protobuf code from api/v1/*.proto
```

Run only the index tests, with verbose output:

```sh
go test ./internal/log/ -run TestIndex -v -count=1
```

## Known limitations

- **No recovery from crashes (yet).** If the process dies before `Close`, the index file keeps
  its zero padding and the entry count is wrong on restart. Planned fix: validate or rebuild
  the index from the store at startup.
- The HTTP server still uses the in-memory log. Everything is lost on restart until the
  persistent log is wired in.

## Progress

### ✅ Done

- **HTTP API**: produce and consume records over JSON, backed by an in-memory log
- **Protobuf `Record`**: message definition and generated Go code
- **Store**: append-only record file with length-prefix framing, buffered writes, and tests
- **Index**: memory-mapped offset → position map with fixed 12-byte entries; grows on open,
  syncs and truncates on close; tests cover reopening from an existing file

### 🔨 Now

- **Segment**: pair a store with an index, convert absolute offsets to relative ones, recover
  the next offset on startup with `Index.Read(-1)`, and report when the segment is full

### 🔜 Coming next

- **Log**: manage many segments, roll over to a new one when the active segment is full, find
  the right segment for a read, delete old segments, and use an `RWMutex` for concurrency
- **Wire the persistent log into the server**, replacing the in-memory log
- **Recovery from crashes**: validate the index against the store at startup (or rebuild it)

### 🗺️ Later

- gRPC API, generated from the protobuf definitions
- Security: TLS, authentication, authorization
- Observability: metrics, tracing, structured logs
- Service discovery and replication between servers
- Consensus with Raft
- Deployment

## Acknowledgements

Based on [*Distributed Services with Go*](https://pragprog.com/titles/tjgo/distributed-services-with-go/)
by Travis Jeffery (Pragmatic Bookshelf). The design and much of the code follow the book.

Changes from the book so far:

- Uses current Go APIs: `os.CreateTemp` instead of the deprecated `ioutil.TempFile`, and the
  current `github.com/tysonmote/gommap` import path
- Stronger index tests: checks that `Read(-1)` returns the last entry, checks every error
  (including on `Close` and when reopening the file), checks that a second `Close` fails, and
  logs values with `t.Logf`
- Planned beyond the book: recovery from crashes (validating the index against the store at
  startup)
