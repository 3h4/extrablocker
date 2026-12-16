package core

// Punycode (RFC 3492), for international domain names. The standard library has no
// IDNA support and this project keeps zero external dependencies.

const (
	pBase        = 36
	pTMin        = 1
	pTMax        = 26
	pSkew        = 38
	pDamp        = 700
	pInitialBias = 72
	pInitialN    = 128
)

func pAdapt(delta, numPoints int, first bool) int {
	if first {
		delta /= pDamp
	} else {
		delta /= 2
	}
	delta += delta / numPoints
	k := 0
	for delta > ((pBase-pTMin)*pTMax)/2 {
		delta /= pBase - pTMin
		k += pBase
	}
	return k + (pBase-pTMin+1)*delta/(delta+pSkew)
}

func pDigit(d int) byte {
	if d < 26 {
		return byte('a' + d)
	}
	return byte('0' + d - 26)
}

func pThreshold(k, bias int) int {
	switch {
	case k <= bias:
		return pTMin
	case k >= bias+pTMax:
		return pTMax
	default:
		return k - bias
	}
}

func punyEncode(input string) (string, bool) {
	cps := []rune(input)
	out := []byte{}
	for _, c := range cps {
		if c < 128 {
			out = append(out, byte(c))
		}
	}
	b := len(out)
	h := b
	if b > 0 {
		out = append(out, '-')
	}
	n, delta, bias := pInitialN, 0, pInitialBias
	for h < len(cps) {
		m := -1
		for _, c := range cps {
			if int(c) >= n && (m < 0 || int(c) < m) {
				m = int(c)
			}
		}
		if m < 0 {
			return "", false
		}
		delta += (m - n) * (h + 1)
		n = m
		for _, c := range cps {
			if int(c) < n {
				delta++
			}
			if int(c) == n {
				q := delta
				for k := pBase; ; k += pBase {
					t := pThreshold(k, bias)
					if q < t {
						break
					}
					out = append(out, pDigit(t+(q-t)%(pBase-t)))
					q = (q - t) / (pBase - t)
				}
				out = append(out, pDigit(q))
				bias = pAdapt(delta, h+1, h == b)
				delta = 0
				h++
			}
		}
		delta++
		n++
	}
	return string(out), true
}

func punyDecode(input string) (string, bool) {
	output := []rune{}
	pos := 0
	if d := lastIndexByte(input, '-'); d >= 0 {
		for _, c := range input[:d] {
			output = append(output, c)
		}
		pos = d + 1
	}
	n, i, bias := pInitialN, 0, pInitialBias
	for pos < len(input) {
		oldi, w := i, 1
		for k := pBase; ; k += pBase {
			if pos >= len(input) {
				return "", false
			}
			c := input[pos]
			pos++
			var dg int
			switch {
			case c >= '0' && c <= '9':
				dg = int(c) - 22
			case c >= 'A' && c <= 'Z':
				dg = int(c) - 'A'
			case c >= 'a' && c <= 'z':
				dg = int(c) - 'a'
			default:
				return "", false
			}
			i += dg * w
			t := pThreshold(k, bias)
			if dg < t {
				break
			}
			w *= pBase - t
		}
		bias = pAdapt(i-oldi, len(output)+1, oldi == 0)
		n += i / (len(output) + 1)
		i %= len(output) + 1
		output = append(output, 0)
		copy(output[i+1:], output[i:])
		output[i] = rune(n)
		i++
	}
	return string(output), true
}

func lastIndexByte(s string, c byte) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == c {
			return i
		}
	}
	return -1
}
