# Parent class for the call_inherited_import and call_imported_method benchmarks; not a benchmark case itself.


class Base:
    def __init__(self, v):
        self.v = v

    def add(self, x):
        return self.v + x
