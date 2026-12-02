import sys


def next_value(x):
    return x + 1


def run(n):
    f = next_value
    total = 0
    for i in range(n):
        total += f(1)
    return total


n = int(sys.argv[1]) if len(sys.argv) > 1 else 1_000_000
print(run(n))
