<?php
function size(array $d): int {
    return count($d);
}

$n = isset($argv[1]) ? (int) $argv[1] : 500000;

$total = 0;
for ($i = 0; $i < $n; $i++) {
    $raw = ["id" => $i, "name" => "x", "tags" => [1, 2], "meta" => ["a" => 1]];
    foreach ($raw as $k => $_) {
        if (!is_string($k)) {
            throw new TypeError("expected string keys");
        }
    }
    $total += size($raw);
}

echo $total, PHP_EOL;
