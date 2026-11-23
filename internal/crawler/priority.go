package crawler

import (
	"net/url"
	"sort"
	"strings"
)

func isNavigationHub(u *url.URL) bool {
	if u == nil || u.RawQuery != "" {
		return false
	}
	path := strings.Trim(u.Path, "/")
	return !strings.ContainsAny(path, "/.{}:") && !strings.Contains(path, "EXPR")
}

// shouldPromoteRelativeEndpoint admits only explicit relative-directory clues
// that resolve under the referring page's directory. These clues are useful,
// but remain below observed anchors in the page scheduler.
func shouldPromoteRelativeEndpoint(source, evidence string, candidate, reference *url.URL) bool {
	if (source != "inline-script:relative" && source != "inline-json:nuxt-data:relative") || evidence != "relative-endpoint" ||
		candidate == nil || reference == nil || candidate.Scheme != reference.Scheme || candidate.Host != reference.Host {
		return false
	}

	basePath := reference.Path
	if !strings.HasSuffix(basePath, "/") {
		slash := strings.LastIndex(basePath, "/")
		if slash < 0 {
			return false
		}
		basePath = basePath[:slash+1]
	}
	basePath = strings.TrimSuffix(basePath, "/")
	if basePath == "" || basePath == "/" {
		return false
	}

	candidatePath := strings.TrimSuffix(candidate.Path, "/")
	return candidatePath == basePath || strings.HasPrefix(candidatePath, basePath+"/")
}

// isSelfExpandingRelativeEndpoint identifies relative-directory clues whose
// candidate or referring page repeats a path context. The evidence/source
// gate keeps this heuristic away from observed links and request calls.
func isSelfExpandingRelativeEndpoint(source, evidence string, candidate, reference *url.URL) bool {
	if !shouldPromoteRelativeEndpoint(source, evidence, candidate, reference) {
		return false
	}
	return hasRepeatedPathContext(candidate.EscapedPath()) || hasRepeatedPathContext(reference.EscapedPath())
}

// isSelfURLSlashAlias identifies a canonical link or OpenGraph URL that points
// back to the same document path using only a trailing-slash variant.
func isSelfURLSlashAlias(source, tag, attribute string, candidate, reference *url.URL) bool {
	linkElement := source == "link" && strings.EqualFold(tag, "link") && strings.EqualFold(attribute, "href")
	openGraphURL := source == "meta-og:url" && strings.EqualFold(tag, "meta") && strings.EqualFold(attribute, "content")
	if (!linkElement && !openGraphURL) ||
		candidate == nil || reference == nil ||
		!strings.EqualFold(candidate.Scheme, reference.Scheme) || !strings.EqualFold(candidate.Host, reference.Host) ||
		candidate.RawQuery != reference.RawQuery || candidate.ForceQuery != reference.ForceQuery {
		return false
	}
	candidatePath, referencePath := candidate.EscapedPath(), reference.EscapedPath()
	if candidatePath == referencePath || strings.HasSuffix(candidatePath, "/") == strings.HasSuffix(referencePath, "/") {
		return false
	}
	return strings.TrimSuffix(candidatePath, "/") == strings.TrimSuffix(referencePath, "/")
}

// hasRepeatedPathContext catches repeated directory segments and recurring
// two- or three-segment contexts. These cycles can grow as relative paths are
// resolved against nested directories.
func hasRepeatedPathContext(path string) bool {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for start := 0; start < len(segments); {
		end := start + 1
		for end < len(segments) && segments[end] == segments[start] {
			end++
		}
		if end-start >= 3 {
			return true
		}
		start = end
	}
	if len(segments) >= 4 {
		firstPairAt := make(map[string]int, len(segments)-1)
		for i := 0; i+1 < len(segments); i++ {
			key := strings.Join(segments[i:i+2], "\x00")
			if previous, ok := firstPairAt[key]; ok {
				if i-previous >= 2 {
					return true
				}
				continue
			}
			firstPairAt[key] = i
		}
	}
	if len(segments) < 6 {
		return false
	}
	firstAt := make(map[string]int, len(segments)-2)
	for i := 0; i+2 < len(segments); i++ {
		key := strings.Join(segments[i:i+3], "\x00")
		if previous, ok := firstAt[key]; ok {
			if i-previous >= 3 {
				return true
			}
			continue
		}
		firstAt[key] = i
	}
	return false
}

// orderTasks 在每一层内做稳定分区：静态资源与常规链接在前，
// 「可以晚一点抓」的页面类任务在后。
//
// 背景：一个 Nuxt 首页的 __NUXT_DATA__ 能给出 200 条站内文档路径。若它们
// 与同层 JS/CSS 一起抢 MaxURLs 配额，实测 JS 提取结果从 62 条掉到 16 条——
// 新增能力反而挤掉了原有召回。sitemap 当年是同类问题，当时的解法是
// 「引导任务延后并入」（bootstrap.go）；这里用「同层内稳定分区」解决。
//
// 只分区、不排序：workers 并发汇总出的顺序本身不具语义，稳定分区足够，
// 也不会改变既有任务的相对次序。
func orderTasks(in []task) []task {
	primary, deferred := partitionTasks(in)
	ordered := append(balanceResources(primary), deferred...)
	return interleaveRSCPageSegments(ordered)
}

// orderTasksStable 在分区之后把每个分区的顺序确定下来。
//
// 背景：runLevel 由多个 worker 并发汇总，任务到达顺序依赖网络时序。配额饱和时
// （vuejs.org 的 -max-urls 300 就是这种情形），「前 300 条是谁」每次都不同，
// 于是同二进制连跑会出现 17 增 / 17 失的子域轮换，基线失去可比性。
//
// 做法是两段纯函数：先按 host 分组并对组内按 URL 排序，再按 host 字母序轮转。
// 轮转保证每个 host 的前几条都能进队列，不会被某一个子域整批挤掉；
// 排序保证顺序只由任务集合决定，与并发完成顺序无关。
// 分区语义不变：deferPage 仍然整体排在资源类之后。
func orderTasksStable(in []task) []task {
	primary, deferred := partitionTasks(in)
	ordered := append(balanceResources(interleaveHosts(primary)), interleaveHosts(deferred)...)
	return interleaveRSCPageSegments(ordered)
}

// A large chunk graph must not exhaust the entire URL budget before any page
// can expose its links. Keep resource priority, but admit one page after each
// four resources. Ordering within each lane remains deterministic.
func balanceResources(in []task) []task {
	var assets, pages, boosted, contexts []task
	for _, t := range in {
		if t.source == "sourcemap:generated" {
			contexts = append(contexts, t)
			continue
		}
		if t.boost {
			boosted = append(boosted, t)
			continue
		}
		path := ""
		if t.url != nil {
			path = strings.ToLower(t.url.Path)
		}
		if resourceTask(t) || strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs") || strings.HasSuffix(path, ".css") || strings.HasSuffix(path, ".map") {
			assets = append(assets, t)
		} else {
			pages = append(pages, t)
		}
	}
	// Branch fairness also applies to page-only frontiers and small resource
	// sets. HTML imports use the same resource classification as depth checks.
	pages = interleavePathBranches(pages, 0)
	assets = interleavePathBranches(assets, 0)
	// Finish already observed dependency chains before starting more sibling
	// resources. The resource limit bounds this preference; pages retain slots.
	sort.SliceStable(assets, func(i, j int) bool { return assets[i].resourceDepth > assets[j].resourceDepth })
	out := append(append(make([]task, 0, len(in)), contexts...), boosted...)
	a, p := 0, 0
	resourceBurst := 4
	if len(pages) >= 8 {
		// A broad navigation frontier should not spend most of a bounded URL
		// budget on sibling assets before visiting its page branches.
		resourceBurst = 2
	}
	for a < len(assets) || p < len(pages) {
		for n := 0; n < resourceBurst && a < len(assets); n++ {
			out = append(out, assets[a])
			a++
		}
		if p < len(pages) {
			out = append(out, pages[p])
			p++
		}
	}
	return out
}

// Recursively share page slots across sibling path branches. A dense subtree
// must not monopolize its parent's lane. No host or path names are privileged.
func interleavePathBranches(in []task, depth int) []task {
	if len(in) < 2 || depth >= 12 {
		return in
	}
	groups := map[string][]task{}
	var keys []string
	deeper := false
	for _, t := range in {
		key := ""
		if t.url != nil {
			parts := strings.Split(strings.Trim(t.url.Path, "/"), "/")
			if depth < len(parts) {
				key = parts[depth]
				deeper = deeper || depth+1 < len(parts)
			}
			if depth == 0 {
				key = t.url.Host + "/" + key
			}
		}
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], t)
	}
	if deeper {
		for _, key := range keys {
			groups[key] = interleavePathBranches(groups[key], depth+1)
		}
	}
	out := make([]task, 0, len(in))
	for n := 0; len(out) < len(in); n++ {
		for _, key := range keys {
			if n < len(groups[key]) {
				out = append(out, groups[key][n])
			}
		}
	}
	return out
}

// partitionTasks 只分区、不排序：workers 汇总出的顺序本身不具语义，
// 这也是 orderTasks 保持稳定的原因。
func partitionTasks(in []task) ([]task, []task) {
	if len(in) < 2 {
		if len(in) == 1 && in[0].deferPage {
			return []task{}, in
		}
		return in, []task{}
	}
	out := make([]task, 0, len(in))
	deferred := make([]task, 0, len(in)/2)
	for _, t := range in {
		if t.deferPage {
			deferred = append(deferred, t)
			continue
		}
		out = append(out, t)
	}
	// primary 内部：boost（分页链下一页）排最前。插入排序，集合小。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].boost && !out[j-1].boost; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, deferred
}

func taskURL(t task) string {
	if t.url == nil {
		return ""
	}
	return t.url.String()
}

func taskHost(t task) string {
	if t.url == nil {
		return ""
	}
	return t.url.Hostname()
}

// interleaveHosts 按 host 轮转合并，组内按 URL 字符串稳定排序。
// 纯函数：同样的输入集合永远得到同样的输出顺序。
func interleaveHosts(in []task) []task {
	if len(in) < 2 {
		return in
	}
	groups := make(map[string][]task, 8)
	for _, t := range in {
		h := taskHost(t)
		groups[h] = append(groups[h], t)
	}
	hosts := make([]string, 0, len(groups))
	for h := range groups {
		hosts = append(hosts, h)
		sort.SliceStable(groups[h], func(i, j int) bool {
			return taskURL(groups[h][i]) < taskURL(groups[h][j])
		})
	}
	// host 顺序也必须是确定的，但不能用纯字典序：主域往往任务最多，
	// 按字母排会把它放到最后，配额饱和时主域资产反而被挤掉。
	// 用「任务数降序 + 字典序兜底」既确定，又保留主域优先的语义。
	sort.Slice(hosts, func(i, j int) bool {
		ni, nj := len(groups[hosts[i]]), len(groups[hosts[j]])
		if ni != nj {
			return ni > nj
		}
		return hosts[i] < hosts[j]
	})

	out := make([]task, 0, len(in))
	for round := 0; len(out) < len(in); round++ {
		progressed := false
		for _, h := range hosts {
			if round < len(groups[h]) {
				out = append(out, groups[h][round])
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return out
}
