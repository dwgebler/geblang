import sys

class Record:
    def __init__(self, id):
        self.id = id
        self.name = ""
        self.email = ""
        self.age = 0
        self.active = True
        self.score = 0.0
        self.tags = []
        self.counts = {}
        self.status = "new"
        self.version = 1
        self.notes = ""
        self.priority = 3


n = int(sys.argv[1]) if len(sys.argv) > 1 else 200_000

total = 0
for i in range(n):
    r = Record(i)
    total += r.priority

print(total)
