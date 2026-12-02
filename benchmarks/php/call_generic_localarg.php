<?php
class Box {
    public int $v;

    public function __construct(int $v) {
        $this->v = $v;
    }

    public function get(): int {
        return $this->v;
    }

    public function add(int $x): int {
        return $this->v + $x;
    }
}

$n = isset($argv[1]) ? (int) $argv[1] : 1000000;

$b = new Box(3);
$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total += $b->add($i % 7);
}

echo $total, PHP_EOL;
