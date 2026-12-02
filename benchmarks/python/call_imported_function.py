import sys

import bench_func_donor

n = int(sys.argv[1]) if len(sys.argv) > 1 else 500_000

f = bench_func_donor.add
total = 0
for i in range(n):
    total = bench_func_donor.add(total, 1)
    total = f(total, 1)

print(total)
