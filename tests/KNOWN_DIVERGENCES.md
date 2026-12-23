# Known VM divergences

`geblang test` runs on the bytecode VM by default. A test file that the VM
cannot compile fails loudly, naming the file and the gap.

This ledger records the rare, temporary exceptions: files that are accepted as
unable to run on the VM for now. Such a file must carry a
`# @vm-divergence: <key>` comment whose key matches a row below; `geblang test`
then runs it on the tree-walking evaluator instead and reports the count in its
summary. The runner cross-validates both directions: an annotation with no row
here, or a row here whose file lacks the annotation, is an error.

Keep this list empty whenever possible. An entry is a promise to fix the VM gap,
not a permanent waiver.

| key | file | reason | date |
|-----|------|--------|------|
| foreign-callback-caught-trace | crossmodule/foreign_callback_caught_trace_test.gb | An error caught inside a callback that an imported module runs with `defer`, or that is reached by calling back into the same module: the VM trace at catch time stops at the callback; the evaluator lists every caller. | 2026-12-17 |
