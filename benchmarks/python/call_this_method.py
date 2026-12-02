import sys

class Walker:
    def __init__(self, v):
        self.v = v

    def step(self, x):
        return self.v + x

    def run(self, n):
        total = 0
        for _ in range(n):
            total += self.step(1)
        return total


n = int(sys.argv[1]) if len(sys.argv) > 1 else 1_000_000

print(Walker(3).run(n))
