"use strict";

const { limit } = require("./bench_vars_donor.js");

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 2_000_000;

let total = 0;
for (let i = 0; i < n; i++) {
    total = total + limit;
}

console.log(total);
