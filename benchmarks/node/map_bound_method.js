"use strict";

class Scaler {
    constructor(factor) {
        this.factor = factor;
    }

    scale(x) {
        return x * this.factor;
    }
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 200_000;
const items = [];
for (let i = 0; i < n; i++) {
    items.push(i % 10);
}
const s = new Scaler(3);
const scaled = items.map(s.scale.bind(s));
console.log(scaled.reduce((a, b) => a + b, 0));
