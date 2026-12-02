"use strict";

const donor = require("./bench_parent_donor.js");

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 500_000;

const b = new donor.Base(3);
let total = 0;
for (let i = 0; i < n; i++) {
    total += b.add(1);
}

console.log(total);
