# Contributing

## Reporting a bug

Open an issue with a short program, what you expected, what happened and the
output of `geblang --version`. Try it with `--disable-vm` as well. The two
runtimes must print the same output, so a difference is always a bug.

Report security problems privately. See [SECURITY.md](SECURITY.md).

## Suggesting a change

Open an issue before you write code for a new feature or a change in behaviour,
so the design can be agreed first. Small fixes to code or documentation can go
straight to a pull request.

## Making a change

You need the Go version in `go.mod`.

```sh
make build     # builds ./geblang
make test      # Go tests, then the language tests
```

`make test` runs the language tests on the default runtime. Run the tests you
add or change on the other one too:

```sh
./geblang test --runtime=evaluator tests/core/your_test.gb
```

- Behaviour must be the same on both runtimes. Add a Go parity test in
  `internal/bytecode/` and a Geblang test under `tests/`.
- Do not weaken or delete a test to make it pass.
- Update the manual in `docs/user/` when behaviour changes.
- Run `gofmt` on Go code and `geblang fmt` on Geblang code.
- Write your own code. If you adapt something, name the source and its licence
  in the pull request.

Contributions are made under the project's MIT licence.
