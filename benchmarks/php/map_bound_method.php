<?php
class Scaler {
    public function __construct(public int $factor) {}

    public function scale(int $x): int {
        return $x * $this->factor;
    }
}

$n = isset($argv[1]) ? (int) $argv[1] : 200000;
$items = [];
for ($i = 0; $i < $n; $i++) {
    $items[] = $i % 10;
}
$s = new Scaler(3);
$scaled = array_map($s->scale(...), $items);
echo array_sum($scaled), PHP_EOL;
