<?php
require_once __DIR__ . '/bench_vars_donor.php';

$limit = BenchVarsDonor::$limit;
$n = isset($argv[1]) ? (int) $argv[1] : 2000000;

$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total = $total + $limit;
}

echo $total, PHP_EOL;
