# Each package's share of statements run, from a merged coverage profile
# (make cover), where a block appears once for each kind of test.
# Profile lines: file.go:start,end statements count
$1 != "mode:" {
	size[$1] = $2
	if ($3 > 0) ran[$1] = 1
}
END {
	for (b in size) {
		pkg = b
		sub(/\/[^\/]*$/, "", pkg)
		sub(/^github\.com\/mechie\/niuet\//, "", pkg)
		all[pkg] += size[b]
		if (b in ran) run[pkg] += size[b]
	}
	for (p in all) printf "%5.1f%%  %s\n", 100 * run[p] / all[p], p
}
