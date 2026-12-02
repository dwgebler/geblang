import sys


class Point:
    def __init__(self, v):
        self.v = v

    def get(self, x):
        return self.v + x


def run(n):
    p = Point(1)
    f = p.get
    total = 0
    for i in range(n):
        total += f(1)
    return total


n = int(sys.argv[1]) if len(sys.argv) > 1 else 1_000_000
print(run(n))
