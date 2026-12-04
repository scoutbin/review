export function plain(): number {
  return 1;
}

export function branches(a: number, b: number, xs: number[]): number {
  let n = 0;
  if (a > 0 && b > 0) {
    n++;
  } else if (a < 0 || b < 0) {
    n--;
  } else {
    n = 2;
  }
  for (const x of xs) {
    if (x > 0) {
      n += x;
    }
  }
  for (const k in xs) {
    n += Number(k);
  }
  for (let i = 0; i < 3; i++) {
    n += i;
  }
  while (n > 100) {
    n--;
  }
  do {
    n++;
  } while (n < 5);
  return n ?? 0;
}

export function switches(v: number): string {
  switch (v) {
    case 1:
      return "one";
    case 2:
      return "two";
    default:
      return "other";
  }
}

export function tries(f: () => void): string {
  try {
    f();
  } catch (e) {
    return v > 0 ? "a" : "b";
  } finally {
    f();
  }
  return "";
}

export const arrow = (xs: number[]): number => {
  return xs.map((x) => (x > 0 ? x : 0)).length;
};

export function deep(a: number, b: number, c: number): number {
  if (a > 0) {
    for (const x of [1]) {
      if (c > 0) {
        return x;
      }
    }
  }
  return 0;
}

class K {
  method(a: number): number {
    if (a > 0) {
      return 1;
    }
    return 0;
  }
}

export function wraps(xs: number[]) {
  return xs.map(function (x: number) {
    return x > 0 && x < 5;
  });
}

export function* gen(xs: number[]) {
  for (const x of xs) {
    yield x;
  }
}
