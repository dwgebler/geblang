import sys

from bench_parent_donor import Base


class Child(Base):
    pass


n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

c = Child(3)
total = 0
for i in range(n):
    total += c.add(1)

print(total)
