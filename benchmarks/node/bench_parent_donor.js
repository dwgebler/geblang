"use strict";

// Parent class for the call_inherited_import and call_imported_method benchmarks; not a benchmark case itself.
class Base {
    constructor(v) {
        this.v = v;
    }

    add(x) {
        return this.v + x;
    }
}

module.exports = { Base };
