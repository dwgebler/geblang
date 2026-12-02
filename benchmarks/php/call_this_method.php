<?php
class Walker {
    public int $v;

    public function __construct(int $v) {
        $this->v = $v;
    }

    public function step(int $x): int {
        return $this->v + $x;
    }

    public function run(int $n): int {
        $total = 0;
        for ($i = 0; $i < $n; $i++) {
            $total += $this->step(1);
        }
        return $total;
    }
}

$n = isset($argv[1]) ? (int) $argv[1] : 1000000;

echo (new Walker(3))->run($n), PHP_EOL;
