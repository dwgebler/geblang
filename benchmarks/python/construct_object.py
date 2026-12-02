import sys

class Point:
    def __init__(self, x, y):
        self.x = x
        self.y = y


n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

total = 0
for i in range(n):
    p = Point(i, 1)
    total += p.y

print(total)
