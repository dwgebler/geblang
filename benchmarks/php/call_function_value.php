<?php
function next_value(int $x): int {
    return $x + 1;
}

function run(int $n): int {
    $f = 'next_value';
    $total = 0;
    for ($i = 0; $i < $n; $i++) {
        $total += $f(1);
    }
    return $total;
}

$n = isset($argv[1]) ? (int) $argv[1] : 1000000;
echo run($n), PHP_EOL;
