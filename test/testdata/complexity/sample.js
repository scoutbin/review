export function plain() {
  return 1;
}

export function branches(a, b, xs) {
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

export function switches(v) {
  switch (v) {
    case 1:
      return "one";
    case 2:
      return "two";
    default:
      return "other";
  }
}

export function tries(f) {
  try {
    f();
  } catch (e) {
    return v > 0 ? "a" : "b";
  } finally {
    f();
  }
  return "";
}

export const arrow = (xs) => {
  return xs.map((x) => (x > 0 ? x : 0)).length;
};

export function deep(a, b, c) {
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
  method(a) {
    if (a > 0) {
      return 1;
    }
    return 0;
  }
}

export function wraps(xs) {
  return xs.map(function (x) {
    return x > 0 && x < 5;
  });
}

export function* gen(xs) {
  for (const x of xs) {
    yield x;
  }
}
