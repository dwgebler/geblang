"use strict";

class Point {
    constructor(v) {
        this.v = v;
    }

    get(x) {
        return this.v + x;
    }
}

function run(n) {
    const p = new Point(1);
    const f = p.get.bind(p);
    let total = 0;
    for (let i = 0; i < n; i++) {
        total += f(1);
    }
    return total;
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 1_000_000;
console.log(run(n));
