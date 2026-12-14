<?php
function add($a, $b) {
    return $a + $b;
}

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$f = 'add';
$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total = add($total, 1);
    $total = $f($total, 1);
}

echo $total, PHP_EOL;
