"use strict";

class Shape {
    constructor(name) {
        this.name = name;
        this.sides = 0;
    }
}

class Square extends Shape {
    constructor(size) {
        super("square");
        this.sides = 4;
        this.size = size;
    }
}

const n = process.argv[2] !== undefined ? parseInt(process.argv[2], 10) : 500_000;

let total = 0;
for (let i = 0; i < n; i++) {
    const s = new Square(i);
    total += s.sides;
}

console.log(total);
