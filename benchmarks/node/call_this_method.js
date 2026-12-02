"use strict";

class Walker {
    constructor(v) {
        this.v = v;
    }

    step(x) {
        return this.v + x;
    }

    run(n) {
        let total = 0;
        for (let i = 0; i < n; i++) {
            total += this.step(1);
        }
        return total;
    }
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 1_000_000;

console.log(new Walker(3).run(n));
