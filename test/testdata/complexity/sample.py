def plain():
    return 1


def branches(a, b, xs):
    n = 0
    if a > 0 and b > 0:
        n += 1
    elif a < 0 or b < 0:
        n -= 1
    else:
        n = 2
    for x in xs:
        if x > 0:
            n += x
    while n > 100:
        n -= 1
    else:
        n = 0
    return [y for y in xs if y > 0]


def tries(f):
    try:
        f()
    except ValueError:
        return 1 if f else 2
    except KeyError:
        return 3
    finally:
        f()
    return 0


def closures(xs):
    g = lambda x: x if x else 0

    def inner(y):
        if y:
            return 1
        return 0

    return g(1) + inner(2)


def matches(v):
    match v:
        case 1:
            return "one"
        case 2:
            return "two"
        case _:
            return "other"


def deep(a, b, c):
    if a:
        for x in b:
            if c:
                return x
    return 0


class K:
    def method(self, a):
        if a:
            return 1
        return 0
