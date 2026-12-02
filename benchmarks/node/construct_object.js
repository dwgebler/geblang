"use strict";

class Point {
    constructor(x, y) {
        this.x = x;
        this.y = y;
    }
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 500_000;

let total = 0;
for (let i = 0; i < n; i++) {
    const p = new Point(i, 1);
    total += p.y;
}

console.log(total);
