"use strict";

function add(a, b) {
    return a + b;
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 500_000;

const f = add;
let total = 0;
for (let i = 0; i < n; i++) {
    total = add(total, 1);
    total = f(total, 1);
}

console.log(total);
