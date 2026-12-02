"use strict";

function adder(base) {
    return (x) => x + base;
}

function run(n) {
    const f = adder(1);
    let total = 0;
    for (let i = 0; i < n; i++) {
        total += f(1);
    }
    return total;
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 1_000_000;
console.log(run(n));
