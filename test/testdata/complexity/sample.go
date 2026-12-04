package sample

func Plain() int {
	return 1
}

func Branches(a, b int, xs []int) int {
	n := 0
	if a > 0 && b > 0 {
		n++
	} else if a < 0 || b < 0 {
		n--
	} else {
		n = 2
	}
	for _, x := range xs {
		if x > 0 {
			n += x
		}
	}
	for i := 0; i < 3; i++ {
		n += i
	}
	return n
}

func Switches(v any, c chan int) string {
	switch a := v.(type) {
	case int:
		return "int"
	case string:
		return a
	default:
		return "other"
	}
	switch {
	case c == nil:
		return "nil"
	}
	select {
	case <-c:
		return "recv"
	default:
	}
	return ""
}

func Closure(xs []int) func() int {
	f := func() int {
		if len(xs) > 0 {
			return 1
		}
		return 0
	}
	return f
}

func Deep(a, b, c int) int {
	if a > 0 {
		for b > 0 {
			if c > 0 {
				return 1
			}
		}
	}
	return 0
}

type T struct{}

func (t *T) Method(a int) int {
	if a > 0 {
		return 1
	}
	return 0
}
