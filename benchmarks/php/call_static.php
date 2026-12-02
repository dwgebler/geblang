<?php
class MathOps {
    public static function next(int $x): int {
        return $x + 1;
    }
}

$n = isset($argv[1]) ? (int) $argv[1] : 1000000;

$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total += MathOps::next(1);
}

echo $total, PHP_EOL;
