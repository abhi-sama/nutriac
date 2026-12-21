# Exhaustive transition tests

Run every phase, event and Boolean flag combination (eight independent cases):

```sh
nutria test examples/exhaustive_domains/main.nutria
nutria test --match "all transitions" --replay=Phase.Running,Event.Stop,true examples/exhaustive_domains/main.nutria
```

Every case must reach an assertion. Replays use the actual enum variants and Boolean value, not their positions.
