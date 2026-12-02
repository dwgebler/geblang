<?php
function adder(int $base): Closure {
    return function (int $x) use ($base): int { return $x + $base; };
}

function run(int $n): int {
    $f = adder(1);
    $total = 0;
    for ($i = 0; $i < $n; $i++) {
        $total += $f(1);
    }
    return $total;
}

$n = isset($argv[1]) ? (int) $argv[1] : 1000000;
echo run($n), PHP_EOL;
