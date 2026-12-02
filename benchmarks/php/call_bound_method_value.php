<?php
class Point {
    public function __construct(public int $v) {}

    public function get(int $x): int {
        return $this->v + $x;
    }
}

function run(int $n): int {
    $p = new Point(1);
    $f = $p->get(...);
    $total = 0;
    for ($i = 0; $i < $n; $i++) {
        $total += $f(1);
    }
    return $total;
}

$n = isset($argv[1]) ? (int) $argv[1] : 1000000;
echo run($n), PHP_EOL;
