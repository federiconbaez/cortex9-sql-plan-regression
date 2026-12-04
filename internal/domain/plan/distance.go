package plan

// Distance es la distancia de edición entre dos árboles ordenados (Zhang y Shasha, 1989) con costo 1 para
// insertar, borrar o reetiquetar un nodo.
func Distance(a, b *Node) int {
	ta, tb := index(a), index(b)
	td := make([][]int, len(ta.labels))
	for i := range td {
		td[i] = make([]int, len(tb.labels))
	}
	for _, i := range ta.keyroots {
		for _, j := range tb.keyroots {
			treeDist(ta, tb, i, j, td)
		}
	}
	return td[len(ta.labels)-1][len(tb.labels)-1]
}

type indexed struct {
	labels   []string // en postorden
	lml      []int    // hoja más a la izquierda de cada nodo
	keyroots []int
}

func index(root *Node) indexed {
	var t indexed
	var rec func(*Node) int
	rec = func(n *Node) int {
		first := -1
		for _, c := range n.Children {
			l := rec(c)
			if first < 0 {
				first = l
			}
		}
		i := len(t.labels)
		t.labels = append(t.labels, n.Label())
		if first < 0 {
			first = i
		}
		t.lml = append(t.lml, first)
		return first
	}
	rec(root)
	seen := map[int]bool{}
	for i := len(t.labels) - 1; i >= 0; i-- {
		if !seen[t.lml[i]] {
			seen[t.lml[i]] = true
			t.keyroots = append(t.keyroots, i)
		}
	}
	for l, r := 0, len(t.keyroots)-1; l < r; l, r = l+1, r-1 {
		t.keyroots[l], t.keyroots[r] = t.keyroots[r], t.keyroots[l]
	}
	return t
}

func treeDist(a, b indexed, i, j int, td [][]int) {
	li, lj := a.lml[i], b.lml[j]
	m, n := i-li+2, j-lj+2
	fd := make([][]int, m)
	for x := range fd {
		fd[x] = make([]int, n)
	}
	for x := 1; x < m; x++ {
		fd[x][0] = fd[x-1][0] + 1
	}
	for y := 1; y < n; y++ {
		fd[0][y] = fd[0][y-1] + 1
	}
	for x := 1; x < m; x++ {
		for y := 1; y < n; y++ {
			ai, bj := li+x-1, lj+y-1
			if a.lml[ai] == li && b.lml[bj] == lj {
				rel := 0
				if a.labels[ai] != b.labels[bj] {
					rel = 1
				}
				fd[x][y] = min(fd[x-1][y]+1, fd[x][y-1]+1, fd[x-1][y-1]+rel)
				td[ai][bj] = fd[x][y]
			} else {
				p, q := a.lml[ai]-li, b.lml[bj]-lj
				fd[x][y] = min(fd[x-1][y]+1, fd[x][y-1]+1, fd[p][q]+td[ai][bj])
			}
		}
	}
}
