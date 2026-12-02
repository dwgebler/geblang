"use strict";

const donor = require("./bench_func_donor.js");

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 500_000;

const f = donor.add;
let total = 0;
for (let i = 0; i < n; i++) {
    total = donor.add(total, 1);
    total = f(total, 1);
}

console.log(total);
