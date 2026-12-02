import sys

import bench_parent_donor

n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

b = bench_parent_donor.Base(3)
total = 0
for i in range(n):
    total += b.add(1)

print(total)
