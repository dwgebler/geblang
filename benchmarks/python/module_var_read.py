import sys

import bench_vars_donor

n = int(sys.argv[1]) if len(sys.argv) > 1 else 2_000_000

total = 0
for i in range(n):
    total = total + bench_vars_donor.limit

print(total)
