import sys

class Box:
    def __init__(self, v):
        self.v = v

    def get(self):
        return self.v

    def add(self, x):
        return self.v + x


n = int(sys.argv[1]) if len(sys.argv) > 1 else 1_000_000

b = Box(3)
total = 0
for i in range(n):
    total += b.add(i % 7)

print(total)
