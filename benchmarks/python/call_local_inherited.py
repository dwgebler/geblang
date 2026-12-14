import sys


class Base:
    def __init__(self, v):
        self.v = v

    def add(self, x):
        return self.v + x


class Child(Base):
    pass


n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

c = Child(3)
total = 0
for i in range(n):
    total += c.add(1)

print(total)
