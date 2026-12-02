"use strict";

class Record {
    id = 0;
    name = "";
    email = "";
    age = 0;
    active = true;
    score = 0.0;
    tags = [];
    counts = {};
    status = "new";
    version = 1;
    notes = "";
    priority = 3;

    constructor(id) {
        this.id = id;
    }
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 200_000;

let total = 0;
for (let i = 0; i < n; i++) {
    const r = new Record(i);
    total += r.priority;
}

console.log(total);
