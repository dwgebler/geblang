"use strict";

class Shape {}

class Square extends Shape {}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 1_000_000;

const s = new Square();
let total = 0;
for (let i = 0; i < n; i++) {
    if (s instanceof Shape) {
        total++;
    }
}

console.log(total);
