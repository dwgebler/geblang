import sys

class Shape:
    def __init__(self, name):
        self.name = name
        self.sides = 0


class Square(Shape):
    def __init__(self, size):
        super().__init__("square")
        self.sides = 4
        self.size = size


n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

total = 0
for i in range(n):
    s = Square(i)
    total += s.sides

print(total)
