import sys


def add(a, b):
    return a + b


n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

f = add
total = 0
for i in range(n):
    total = add(total, 1)
    total = f(total, 1)

print(total)
