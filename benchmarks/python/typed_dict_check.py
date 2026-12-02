import sys


def size(d):
    if not isinstance(d, dict):
        raise TypeError("expected dict")
    return len(d)


n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

total = 0
for i in range(n):
    raw = {"id": i, "name": "x", "tags": [1, 2], "meta": {"a": 1}}
    if not all(isinstance(k, str) for k in raw):
        raise TypeError("expected string keys")
    total += size(raw)

print(total)
