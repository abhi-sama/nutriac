# Explicit wall-clock access

Without arguments the example runs with a fixed evaluation timestamp, so
it works offline and can be replayed. To use the live clock instead:

```sh
nutria --allow-clock examples/datetime_now/main.nutria --live
```

The CLI flag grants clock access; the script argument chooses the live mode.
In live mode the example reads the clock once and passes that timestamp to
the report. Without the grant the live call fails with N3033. The runner can
instead grant `"clock": {"read": true}` in a version 1 capabilities file.
The Playground has no live clock access.
