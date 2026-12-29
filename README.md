# yamux

[![BloodPkg](https://bloodpkg.org/badge/anonjon/blood-yamux.svg)](https://bloodpkg.org/pkg/anonjon/blood-yamux/)

Many independent streams over one connection, in [Blood](https://blood-lang.org). It speaks the
[yamux protocol](https://github.com/hashicorp/yamux/blob/master/spec.md), so the other end can be
HashiCorp's Go package or anything else that does.

Use it when two programs share one TCP connection and need several conversations on it at once, such
as a tunnel, a proxy or an agent that a server calls back.

There are two packages, both in Blood alone, with no FFI:

- **`yamux.tcp`** connects, moves the bytes, and handles time limits and dead peers. Start here.
- **`yamux`** is the protocol on its own. It does no I/O and needs no capabilities, so you can run it
  over TLS, a pipe or a WebSocket.

## Install

```sh
blood pkg add github:AnonJon/blood-yamux@v0.1.0 --path tcp --name yamux.tcp --caps Clock,Net
```

For the protocol alone:

```sh
blood pkg add github:AnonJon/blood-yamux@v0.1.0 --path core --name yamux
```

## Over TCP

This sends one request on its own stream and returns the reply:

```blood
fn ask(addr: std.sys.SocketAddr, request: str) -> std.bytes.Bytes
    needs { std.sys.Net, std.sys.Poll, std.sys.Clock }
    fails { std.sys.IoError, yamux.tcp.Error }
{
    let conn = yamux.tcp.connect(addr, yamux.tcp.Options {})?
    defer yamux.tcp.Conn.close(move conn)

    let limit: Option<std.time.Duration> = .Some(std.time.seconds(5))
    let stream = conn.open_stream()?
    conn.write(stream, request, limit)?
    conn.finish(stream)?

    let reply = std.bytes.Bytes.new()
    while conn.read(stream, mut reply, 65536, limit)? > 0 {}
    reply
}
```

| Call | Does |
| --- | --- |
| `connect(addr, options)` | Dials a server |
| `accept(listener, options)` | Waits for the next client on a listening socket |
| `from_fd(move fd, side, options)` | Takes over a socket you already have |
| `open_stream()`, `accept_stream(within)` | Opens a stream, or waits for the peer to |
| `write(id, bytes, within)` | Sends all of `bytes`, waiting while the peer has no room |
| `read(id, mut into, max, within)` | Waits for data and returns how much; 0 at the end |
| `next_event(within)` | Waits for something to happen on any stream |
| `finish(id)` | Ends your side; the peer can still write |
| `reset(id)` | Drops a stream at once |
| `go_away(code)` | Takes no new streams |
| `close(move conn)` | Sends what's left and closes |

- **Time limits:** `within` is how long that call may wait, `.None` for no limit. After `TimedOut` the
  connection still works. For `write`, `written` says how much was taken, so you can carry on from
  there.
- **Dead peers:** after 30 seconds of quiet it pings, and if nothing comes back in 10 more every call
  fails with `Silent`. Change these with `ping_after` and `patience` in `Options`.
- **Nothing happens between your calls.** Pings are answered, and data for every stream is taken in,
  while you're in one. HashiCorp's side gives up on a peer that doesn't answer for 10 seconds, so if
  you'll be busy for longer, call `next_event` with a `within` of zero now and then.
- **One connection, one task.** To serve several clients, give each its own.
- **Closing** waits up to `patience` for the peer to take what was sent.
- **Two ends that only write** can wait for each other forever once both windows are full. If you send
  more than 256 KiB before reading the reply, use a `within` and read in between.
- **It isn't encrypted.** Put it behind a TLS proxy, or run `yamux` over your own TLS connection.
- **It doesn't check who is connecting.** Anyone who can reach the port can open streams, so check a
  token or password yourself, and only send one over an encrypted connection.

## The protocol alone

A session turns bytes from the peer into events, and your calls into bytes for the peer:

```blood
let session = yamux.Session.client()
let stream = session.open()?
let _ = session.write(stream, "hello")?

// Send this, then say how much was sent.
send(session.outgoing())
session.sent(session.outgoing().len())

// Whenever bytes arrive:
session.receive(arrived)?
while session.next_event() is .Some(event) {
    if event is .Readable(id) { let _ = session.read(id, mut into, 65536)? }
}
```

| Call | Does |
| --- | --- |
| `Session.client()`, `.server()` | The end that dialed, and the end that was dialed |
| `receive(bytes)` | Takes bytes from the peer, cut anywhere |
| `next_event()` | What happened, oldest first |
| `outgoing()`, `sent(n)` | The bytes to send, and how many of them you did |
| `open()` | Opens a stream and returns its id |
| `write(id, bytes)` | Queues what the peer has room for and returns how much |
| `read(id, mut into, max)` | Takes unread bytes, which lets the peer send more |
| `unread(id)`, `at_end(id)` | How much there is to read, and whether that was all |
| `finish(id)`, `reset(id)` | Ends your side, or drops the stream at once |
| `ping()`, `go_away(code)` | Checks the peer is there; takes no new streams |

- **Writes can be short.** When `write` takes less than you gave it, keep the rest until `Writable`.
- **`outgoing` isn't bounded.** Send it before writing much more, and stop receiving from a peer that
  won't take it.
- **There is no clock inside.** Call `ping` on a timer to notice a dead peer.

[`interop/main.blood`](interop/main.blood) has a client and an echo server for each package.

## Both

- **Memory is bounded by reading.** The peer can't send past a stream's window, 256 KiB unless you
  change it, until you read. It can have `max_streams` open, 256 unless you change it, so it can make
  you hold that many windows.
- **Streams are accepted as they arrive.** `reset` one you don't want.
- **A peer that breaks the protocol** ends the connection with `Broken`, and is told so.

## Compatibility

Tested with Blood 0.0.19 on macOS (arm64) and Linux (x86-64 and arm64), and with 0.0.24 on macOS,
in both directions against HashiCorp's yamux 0.1.2. Blood is pre-alpha, so later compilers may need
changes.

```sh
blood test
blood build interop.main -o /tmp/interop && (cd interop && go run . /tmp/interop)
```

## License

[MIT](LICENSE)
