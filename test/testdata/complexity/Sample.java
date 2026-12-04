class Sample {
    int plain() {
        return 1;
    }

    int branches(int a, int b, int[] xs) {
        int n = 0;
        if (a > 0 && b > 0) {
            n++;
        } else if (a < 0 || b < 0) {
            n--;
        } else {
            n = 2;
        }
        for (int x : xs) {
            if (x > 0) {
                n += x;
            }
        }
        for (int i = 0; i < 3; i++) {
            n += i;
        }
        while (n > 100) {
            n--;
        }
        do {
            n++;
        } while (n < 5);
        return n;
    }

    String switches(int v) {
        switch (v) {
            case 1:
                return "one";
            case 2:
            case 3:
                return "few";
            default:
                return "other";
        }
    }

    String arrows(int v) {
        return switch (v) {
            case 1 -> "one";
            case 2 -> "two";
            default -> "other";
        };
    }

    String tries(Runnable f) {
        try {
            f.run();
        } catch (IllegalStateException e) {
            return a > 0 ? "a" : "b";
        } catch (RuntimeException e) {
            return "c";
        } finally {
            f.run();
        }
        return "";
    }

    Runnable lambda(int[] xs) {
        return () -> {
            if (xs.length > 0) {
                System.out.println(1);
            }
        };
    }

    int deep(int a, int b, int c) {
        if (a > 0) {
            for (int x = 0; x < b; x++) {
                if (c > 0) {
                    return 1;
                }
            }
        }
        return 0;
    }

    Sample(int a) {
        if (a > 0) {
            this.n = a;
        }
    }

    abstract static class Abs {
        abstract int none();
    }
}
