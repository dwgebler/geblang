"use strict";

class MathOps {
    static next(x) {
        return x + 1;
    }
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 1_000_000;

let total = 0;
for (let i = 0; i < n; i++) {
    total += MathOps.next(1);
}

console.log(total);
