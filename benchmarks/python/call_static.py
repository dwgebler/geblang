import sys

class MathOps:
    @staticmethod
    def next(x):
        return x + 1


n = int(sys.argv[1]) if len(sys.argv) > 1 else 1_000_000

total = 0
for i in range(n):
    total += MathOps.next(1)

print(total)
