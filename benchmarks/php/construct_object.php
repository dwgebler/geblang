<?php
class Point {
    public int $x;
    public int $y;

    public function __construct(int $x, int $y) {
        $this->x = $x;
        $this->y = $y;
    }
}

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$total = 0;
for ($i = 0; $i < $n; $i++) {
    $p = new Point($i, 1);
    $total += $p->y;
}

echo $total, PHP_EOL;
