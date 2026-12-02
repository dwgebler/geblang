<?php
class Shape {
    public string $name;
    public int $sides = 0;

    public function __construct(string $name) {
        $this->name = $name;
    }
}

class Square extends Shape {
    public int $size;

    public function __construct(int $size) {
        parent::__construct("square");
        $this->sides = 4;
        $this->size = $size;
    }
}

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$total = 0;
for ($i = 0; $i < $n; $i++) {
    $s = new Square($i);
    $total += $s->sides;
}

echo $total, PHP_EOL;
