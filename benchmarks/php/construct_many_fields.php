<?php
class Record {
    public int $id;
    public string $name = "";
    public string $email = "";
    public int $age = 0;
    public bool $active = true;
    public float $score = 0.0;
    public array $tags = [];
    public array $counts = [];
    public string $status = "new";
    public int $version = 1;
    public string $notes = "";
    public int $priority = 3;

    public function __construct(int $id) {
        $this->id = $id;
    }
}

$n = isset($argv[1]) ? (int) $argv[1] : 200000;

$total = 0;
for ($i = 0; $i < $n; $i++) {
    $r = new Record($i);
    $total += $r->priority;
}

echo $total, PHP_EOL;
