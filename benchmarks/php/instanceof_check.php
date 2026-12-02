<?php
class Shape {}

class Square extends Shape {}

$n = isset($argv[1]) ? (int) $argv[1] : 1000000;

$s = new Square();
$total = 0;
for ($i = 0; $i < $n; $i++) {
    if ($s instanceof Shape) {
        $total++;
    }
}

echo $total, PHP_EOL;
