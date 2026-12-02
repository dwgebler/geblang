<?php
// Parent class for the call_inherited_import and call_imported_method benchmarks; not a benchmark case itself.
class Base {
    public int $v;

    public function __construct(int $v) {
        $this->v = $v;
    }

    public function add(int $x): int {
        return $this->v + $x;
    }
}
