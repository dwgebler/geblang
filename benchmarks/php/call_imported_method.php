<?php
require_once __DIR__ . '/bench_parent_donor.php';

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$b = new Base(3);
$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total += $b->add(1);
}

echo $total, PHP_EOL;
