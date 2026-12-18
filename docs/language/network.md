# HTTPS JSON

Import `net/http` and call `http.TryGetJSON(url)` to make a single HTTPS GET
and decode its body using Nutria's normal JSON decoder. The successful
`Result` contains the decoded value, including scalar values and null.

Native scripts are offline unless the runner passes `--allow-net=hostname`
before the script filename. Repeat the flag to allow another exact host
(no subdomain matching or wildcards). `--allow-net=all` permits any public
HTTPS destination; use it only when you trust the script. These grants
apply to this run only. Only port 443 is supported. Local and private
destinations are not permitted, even with `all`. Nutria does not use
environment proxies or follow redirects. REPL, tests and WebAssembly have
no live networking. The [example](../../examples/https_json) has a bundled
JSON response for offline runs.

When embedding Nutria in Go, populate `RunOptions.HTTPSHosts` with exact host
names. The default is no access, and embedding does not accept `all`.
The same HTTPS destination and response limits apply.

The request, including body transfer, has a 10-second deadline, and the
decoded HTTP body may not exceed 1 MiB. No partial result is returned.

| Result code | Meaning |
| --- | --- |
| `invalid_url` | Not a usable absolute URL, or contains credentials or a fragment |
| `timeout` | The request did not finish before the deadline |
| `request_failed` | DNS, connection, TLS or body read failed |
| `redirect` | The server returned a 3xx response; no follow-up request was made |
| `http_status` | The server returned another non-2xx response |
| `response_too_large` | The response body exceeded 1 MiB |
| `invalid_json` | The body was not valid Nutria JSON |

Policy denials stop at the call site with `N3004`. Wrong argument types,
wrong argument count, and existing interpreter limits (e.g. JSON depth)
remain fatal. Error messages omit URL query strings and response bodies.
