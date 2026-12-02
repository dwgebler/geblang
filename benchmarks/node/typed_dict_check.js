"use strict";

function size(d) {
    if (typeof d !== "object" || d === null) {
        throw new TypeError("expected object");
    }
    return Object.keys(d).length;
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 500_000;

let total = 0;
for (let i = 0; i < n; i++) {
    const raw = { id: i, name: "x", tags: [1, 2], meta: { a: 1 } };
    for (const k of Object.keys(raw)) {
        if (typeof k !== "string") {
            throw new TypeError("expected string keys");
        }
    }
    total += size(raw);
}

console.log(total);
