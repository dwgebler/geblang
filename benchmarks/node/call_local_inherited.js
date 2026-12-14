"use strict";

class Base {
    constructor(v) {
        this.v = v;
    }

    add(x) {
        return this.v + x;
    }
}

class Child extends Base {}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 500_000;

const c = new Child(3);
let total = 0;
for (let i = 0; i < n; i++) {
    total += c.add(1);
}

console.log(total);
