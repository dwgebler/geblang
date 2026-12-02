import sys


def adder(base):
    return lambda x: x + base


def run(n):
    f = adder(1)
    total = 0
    for i in range(n):
        total += f(1)
    return total


n = int(sys.argv[1]) if len(sys.argv) > 1 else 1_000_000
print(run(n))
