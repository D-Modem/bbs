# Call statistics

The BBS keeps call statistics for each user. For each way in (`telnet`,
`ssh`, `tn3270`, `tn5250`, `rlogin`, `modem`, `web terminal` and the
other front ends), the statistics show:

- The number of calls.
- The total connected time.
- The total bytes from the caller and to the caller.

The statistics also keep all the calls of each user. The BBS does not
delete them. For each call, they show:

- The way in.
- The connect rate (`tx/rx` bit/s) and the modulation (for example,
  V.34) of a modem call. For other calls, these are empty.
- The bytes from the caller and to the caller.
- The date and time of the start and of the end of the call.

A call starts when the caller connects and ends when the caller leaves
the node. The BBS keeps statistics only for calls with a login.

## Where the statistics come from

- The way in is the `via` of the `[listen]` (by default, its type). A
  telnet call from a 3270 or a 5250 terminal is `tn3270` or `tn5250`.
- The connect rate and the modulation come from the session header
  (`DMODEM_RATE` or `MODEM_RATE`, `DMODEM_MODULATION` or
  `MODEM_MODULATION`). app_dmodem and dmodem-login send them.
- The BBS counts the bytes of each connection of a `[listen]` (also
  TLS and SSH, after the encryption) and of the web terminal. It does
  not count the bytes of the session header.
- The front ends that have their own protocol (AOL, AIM and ICQ, MSN,
  Yahoo, IRC) keep the time of their calls but do not count the bytes.
  For these calls, the bytes are "not counted".

## A line from dmodem-login (handoff)

When dmodem-login hands the line to the BBS (`handoff = yes`), the BBS
counts the bytes of the session. When the BBS gives the line back, it
sends the bytes on the connection before it closes it:

```
BYTES_FROM_CALLER=1234
BYTES_TO_CALLER=56789
```

dmodem-login adds these bytes to its own call statistics. app_dmodem
ignores the lines.

## See the statistics

- A caller sees their totals and their last 5 calls in **Your profile**,
  with **U** (Your calls), or with PF13 on a 3270 or 5250 terminal.
- The HTTP API gives them: `GET /api/v1/me/calls` (refer to
  [HTTP API](HTTP-API)). It gives the last 5 calls. To get more, use
  `?limit=` (up to 1000) and `?offset=`.

## Where the statistics are kept

The statistics are in two tables of the database:

| Table | What it keeps |
|-------|---------------|
| `call_totals` | The totals of each user by way in. |
| `call_log` | All the calls of each user. |

When you delete a user, the statistics of the user are deleted too.
`bbs db copy` copies the two tables.
