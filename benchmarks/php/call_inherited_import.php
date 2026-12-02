<?php
require_once __DIR__ . '/bench_parent_donor.php';

class Child extends Base {}

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$c = new Child(3);
$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total += $c->add(1);
}

echo $total, PHP_EOL;
