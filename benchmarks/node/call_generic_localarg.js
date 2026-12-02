"use strict";

class Box {
    constructor(v) {
        this.v = v;
    }

    get() {
        return this.v;
    }

    add(x) {
        return this.v + x;
    }
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 1_000_000;

const b = new Box(3);
let total = 0;
for (let i = 0; i < n; i++) {
    total += b.add(i % 7);
}

console.log(total);
