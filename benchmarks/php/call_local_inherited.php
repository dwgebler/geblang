<?php
class Base {
    public int $v;

    public function __construct(int $v) {
        $this->v = $v;
    }

    public function add(int $x): int {
        return $this->v + $x;
    }
}

class Child extends Base {}

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$c = new Child(3);
$total = 0;
for ($i = 0; $i < $n; $i++) {
    $total += $c->add(1);
}

echo $total, PHP_EOL;
