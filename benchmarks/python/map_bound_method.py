import sys


class Scaler:
    def __init__(self, factor):
        self.factor = factor

    def scale(self, x):
        return x * self.factor


n = int(sys.argv[1]) if len(sys.argv) > 1 else 200_000
items = [i % 10 for i in range(n)]
s = Scaler(3)
scaled = list(map(s.scale, items))
print(sum(scaled))
