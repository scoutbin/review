fn plain() -> i32 {
    1
}

fn branches(a: i32, b: i32, xs: &[i32]) -> i32 {
    let mut n = 0;
    if a > 0 && b > 0 {
        n += 1;
    } else if a < 0 || b < 0 {
        n -= 1;
    } else {
        n = 2;
    }
    for x in xs {
        if *x > 0 {
            n += x;
        }
    }
    while n > 100 {
        n -= 1;
    }
    loop {
        break;
    }
    if let Some(v) = xs.first() {
        n += v;
    }
    n
}

fn matches(v: i32) -> &'static str {
    match v {
        1 => "one",
        2 => "two",
        _ => "other",
    }
}

fn closure(xs: &[i32]) -> i32 {
    let f = |x: i32| if x > 0 { x } else { 0 };
    f(xs.len() as i32)
}

fn deep(a: i32, b: i32, c: i32) -> i32 {
    if a > 0 {
        for _ in 0..b {
            if c > 0 {
                return 1;
            }
        }
    }
    0
}

struct T;

impl T {
    fn method(&self, a: i32) -> i32 {
        if a > 0 {
            return 1;
        }
        0
    }
}

fn refs(a: &&i32) -> bool {
    **a > 1
}
