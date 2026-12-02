import sys

class Shape:
    pass


class Square(Shape):
    pass


n = int(sys.argv[1]) if len(sys.argv) > 1 else 1_000_000

s = Square()
total = 0
for i in range(n):
    if isinstance(s, Shape):
        total += 1

print(total)
