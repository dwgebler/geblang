<?php
require_once __DIR__ . '/bench_func_donor.php';

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$f = 'bench_func_donor_add';
$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total = bench_func_donor_add($total, 1);
    $total = $f($total, 1);
}

echo $total, PHP_EOL;
