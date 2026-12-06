package syllafmt

// lang_zh.go — full-coverage Mandarin Hanzi -> katakana approximate G2P
// backed by github.com/mozillazg/go-pinyin (MIT, ~41,900 Simplified &
// Traditional CJK ideographs), common polyphone phrase/character overrides,
// and an exhaustive syllable -> katakana mapper using only phonemes present
// in kataDigraph/kataMono so no Chinese character is silently dropped or falls
// back to Japanese MeCab readings when ZhApprox (ZH dict) is enabled.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/mozillazg/go-pinyin"
)

// zhPhrasesGZ holds a losslessly pruned Mandarin polyphone phrase table
// (2,825 entries reproducing all 47,154 phrases of mozillazg/phrase-pinyin-data
// v0.20.1, MIT License, Copyright (c) 2017 mozillazg, plus curated zhPolyPhrases
// overrides below). Lazily decompressed on first ZH dict call.
//
//go:embed zh_phrases.txt.gz
var zhPhrasesGZ []byte

type zhPhraseEntry struct {
	text string
	syls []string // normalized tone-free pinyin syllables (v = ü)
}

// High-frequency Mandarin polyphone phrases (matched greedily, longest first).
var zhPolyPhrases = []zhPhraseEntry{
	{"对不起", []string{"dui", "bu", "qi"}},
	{"没关系", []string{"mei", "guan", "xi"}},
	{"为什么", []string{"wei", "shen", "me"}},
	{"差不多", []string{"cha", "bu", "duo"}},
	{"差一点", []string{"cha", "yi", "dian"}},
	{"行不行", []string{"xing", "bu", "xing"}},
	{"不得不", []string{"bu", "de", "bu"}},
	{"数一数", []string{"shu", "yi", "shu"}},
	{"什么", []string{"shen", "me"}},
	{"怎么", []string{"zen", "me"}},
	{"这么", []string{"zhe", "me"}},
	{"那么", []string{"na", "me"}},
	{"没有", []string{"mei", "you"}},
	{"没了", []string{"mei", "le"}},
	{"音乐", []string{"yin", "yue"}},
	{"乐器", []string{"yue", "qi"}},
	{"乐队", []string{"yue", "dui"}},
	{"快乐", []string{"kuai", "le"}},
	{"睡觉", []string{"shui", "jiao"}},
	{"午觉", []string{"wu", "jiao"}},
	{"觉得", []string{"jue", "de"}},
	{"感觉", []string{"gan", "jue"}},
	{"听觉", []string{"ting", "jue"}},
	{"视觉", []string{"shi", "jue"}},
	{"便宜", []string{"pian", "yi"}},
	{"方便", []string{"fang", "bian"}},
	{"银行", []string{"yin", "hang"}},
	{"行业", []string{"hang", "ye"}},
	{"一行", []string{"yi", "hang"}},
	{"运行", []string{"yun", "xing"}},
	{"执行", []string{"zhi", "xing"}},
	{"进行", []string{"jin", "xing"}},
	{"行为", []string{"xing", "wei"}},
	{"行动", []string{"xing", "dong"}},
	{"旅行", []string{"lv", "xing"}},
	{"流行", []string{"liu", "xing"}},
	{"重要", []string{"zhong", "yao"}},
	{"重量", []string{"zhong", "liang"}},
	{"体重", []string{"ti", "zhong"}},
	{"严重", []string{"yan", "zhong"}},
	{"尊重", []string{"zun", "zhong"}},
	{"重音", []string{"zhong", "yin"}},
	{"重新", []string{"chong", "xin"}},
	{"重复", []string{"chong", "fu"}},
	{"重启", []string{"chong", "qi"}},
	{"长大", []string{"zhang", "da"}},
	{"成长", []string{"cheng", "zhang"}},
	{"增长", []string{"zeng", "zhang"}},
	{"长得", []string{"zhang", "de"}},
	{"长度", []string{"chang", "du"}},
	{"长短", []string{"chang", "duan"}},
	{"因为", []string{"yin", "wei"}},
	{"以为", []string{"yi", "wei"}},
	{"作为", []string{"zuo", "wei"}},
	{"成为", []string{"cheng", "wei"}},
	{"还是", []string{"hai", "shi"}},
	{"还有", []string{"hai", "you"}},
	{"还好", []string{"hai", "hao"}},
	{"还没", []string{"hai", "mei"}},
	{"归还", []string{"gui", "huan"}},
	{"还给", []string{"huan", "gei"}},
	{"回答", []string{"hui", "da"}},
	{"答应", []string{"da", "ying"}},
	{"应该", []string{"ying", "gai"}},
	{"应用", []string{"ying", "yong"}},
	{"头发", []string{"tou", "fa"}},
	{"发现", []string{"fa", "xian"}},
	{"发音", []string{"fa", "yin"}},
	{"发送", []string{"fa", "song"}},
	{"了解", []string{"liao", "jie"}},
	{"解决", []string{"jie", "jue"}},
	{"解释", []string{"jie", "shi"}},
	{"暖和", []string{"nuan", "huo"}},
	{"和平", []string{"he", "ping"}},
	{"首都", []string{"shou", "du"}},
	{"都市", []string{"du", "shi"}},
	{"都是", []string{"dou", "shi"}},
	{"都有", []string{"dou", "you"}},
	{"都没", []string{"dou", "mei"}},
	{"都能", []string{"dou", "neng"}},
	{"都会", []string{"dou", "hui"}},
	{"会计", []string{"kuai", "ji"}},
	{"不会", []string{"bu", "hui"}},
	{"机会", []string{"ji", "hui"}},
	{"大夫", []string{"dai", "fu"}},
	{"大家", []string{"da", "jia"}},
	{"告诉", []string{"gao", "su"}},
	{"调整", []string{"tiao", "zheng"}},
	{"调音", []string{"tiao", "yin"}},
	{"空调", []string{"kong", "tiao"}},
	{"强调", []string{"qiang", "diao"}},
	{"音调", []string{"yin", "diao"}},
	{"声调", []string{"sheng", "diao"}},
	{"低调", []string{"di", "diao"}},
	{"下载", []string{"xia", "zai"}},
	{"加载", []string{"jia", "zai"}},
	{"转载", []string{"zhuan", "zai"}},
	{"转换", []string{"zhuan", "huan"}},
	{"转发", []string{"zhuan", "fa"}},
	{"转身", []string{"zhuan", "shen"}},
	{"转动", []string{"zhuan", "dong"}},
	{"旋转", []string{"xuan", "zhuan"}},
	{"出差", []string{"chu", "chai"}},
	{"差别", []string{"cha", "bie"}},
	{"差距", []string{"cha", "ju"}},
	{"参加", []string{"can", "jia"}},
	{"参数", []string{"can", "shu"}},
	{"参考", []string{"can", "kao"}},
	{"人参", []string{"ren", "shen"}},
	{"角色", []string{"jue", "se"}},
	{"主角", []string{"zhu", "jue"}},
	{"模样", []string{"mu", "yang"}},
	{"模型", []string{"mo", "xing"}},
	{"模式", []string{"mo", "shi"}},
	{"模糊", []string{"mo", "hu"}},
	{"干嘛", []string{"gan", "ma"}},
	{"干活", []string{"gan", "huo"}},
	{"干净", []string{"gan", "jing"}},
	{"处理", []string{"chu", "li"}},
	{"到处", []string{"dao", "chu"}},
	{"相处", []string{"xiang", "chu"}},
	{"切换", []string{"qie", "huan"}},
	{"一切", []string{"yi", "qie"}},
	{"亲切", []string{"qin", "qie"}},
	{"确实", []string{"que", "shi"}},
	{"的确", []string{"di", "que"}},
	{"目的", []string{"mu", "di"}},
	{"真的", []string{"zhen", "de"}},
	{"别的", []string{"bie", "de"}},
	{"好的", []string{"hao", "de"}},
	{"我的", []string{"wo", "de"}},
	{"你的", []string{"ni", "de"}},
	{"他的", []string{"ta", "de"}},
	{"她的", []string{"ta", "de"}},
	{"它的", []string{"ta", "de"}},
	{"是的", []string{"shi", "de"}},
	{"地道", []string{"di", "dao"}},
	{"地方", []string{"di", "fang"}},
	{"地图", []string{"di", "tu"}},
	{"地址", []string{"di", "zhi"}},
	{"慢慢地", []string{"man", "man", "de"}},
	{"轻轻地", []string{"qing", "qing", "de"}},
	{"得到", []string{"de", "dao"}},
	{"获得", []string{"huo", "de"}},
	{"变得", []string{"bian", "de"}},
	{"值得", []string{"zhi", "de"}},
	{"记得", []string{"ji", "de"}},
	{"着急", []string{"zhao", "ji"}},
	{"睡着", []string{"shui", "zhao"}},
	{"着迷", []string{"zhao", "mi"}},
	{"看着", []string{"kan", "zhe"}},
	{"听着", []string{"ting", "zhe"}},
	{"说着", []string{"shuo", "zhe"}},
	{"笑着", []string{"xiao", "zhe"}},
	{"走着", []string{"zou", "zhe"}},
	{"等着", []string{"deng", "zhe"}},
	{"拿着", []string{"na", "zhe"}},
	{"带着", []string{"dai", "zhe"}},
	{"用着", []string{"yong", "zhe"}},
	{"活着", []string{"huo", "zhe"}},
	{"或者", []string{"huo", "zhe"}},
	{"关系", []string{"guan", "xi"}},
	{"系统", []string{"xi", "tong"}},
	{"联系", []string{"lian", "xi"}},
	{"系鞋带", []string{"ji", "xie", "dai"}},
	{"几乎", []string{"ji", "hu"}},
	{"几个", []string{"ji", "ge"}},
	{"放假", []string{"fang", "jia"}},
	{"假装", []string{"jia", "zhuang"}},
	{"假设", []string{"jia", "she"}},
	{"如果", []string{"ru", "guo"}},
	{"但是", []string{"dan", "shi"}},
	{"虽然", []string{"sui", "ran"}},
	{"可以", []string{"ke", "yi"}},
	{"所以", []string{"suo", "yi"}},
	{"而且", []string{"er", "qie"}},
	{"数字", []string{"shu", "zi"}},
	{"数据", []string{"shu", "ju"}},
	{"数学", []string{"shu", "xue"}},
	{"困难", []string{"kun", "nan"}},
	{"难过", []string{"nan", "guo"}},
	{"灾难", []string{"zai", "nan"}},
	{"爱好", []string{"ai", "hao"}},
	{"好奇", []string{"hao", "qi"}},
	{"好玩", []string{"hao", "wan"}},
	{"好看", []string{"hao", "kan"}},
	{"好像", []string{"hao", "xiang"}},
	{"喜欢", []string{"xi", "huan"}},
	{"知道", []string{"zhi", "dao"}},
	{"明白", []string{"ming", "bai"}},
	{"谢谢", []string{"xie", "xie"}},
	{"你好", []string{"ni", "hao"}},
	{"再见", []string{"zai", "jian"}},
	{"拜拜", []string{"bai", "bai"}},
	{"哈哈", []string{"ha", "ha"}},
	{"咱们", []string{"zan", "men"}},
	{"名字", []string{"ming", "zi"}},
	{"孩子", []string{"hai", "zi"}},
	{"东西", []string{"dong", "xi"}},
	{"时候", []string{"shi", "hou"}},
	{"时间", []string{"shi", "jian"}},
	{"高兴", []string{"gao", "xing"}},
	{"兴奋", []string{"xing", "fen"}},
	{"兴趣", []string{"xing", "qu"}},
	{"降落", []string{"jiang", "luo"}},
	{"降低", []string{"jiang", "di"}},
	{"投降", []string{"tou", "xiang"}},
	{"省略", []string{"sheng", "lve"}},
	{"反省", []string{"fan", "xing"}},
	{"弹琴", []string{"tan", "qin"}},
	{"反弹", []string{"fan", "tan"}},
	{"子弹", []string{"zi", "dan"}},
	{"炸弹", []string{"zha", "dan"}},
	{"导弹", []string{"dao", "dan"}},
	{"藏起来", []string{"cang", "qi", "lai"}},
	{"收藏", []string{"shou", "cang"}},
	{"西藏", []string{"xi", "zang"}},
	{"宝藏", []string{"bao", "zang"}},
	{"薄荷", []string{"bo", "he"}},
	{"恶心", []string{"e", "xin"}},
	{"厌恶", []string{"yan", "wu"}},
	{"罪恶", []string{"zui", "e"}},
	{"漂亮", []string{"piao", "liang"}},
	{"飘浮", []string{"piao", "fu"}},
	{"频率", []string{"pin", "lv"}},
	{"效率", []string{"xiao", "lv"}},
	{"概率", []string{"gai", "lv"}},
	{"比率", []string{"bi", "lv"}},
	{"手机", []string{"shou", "ji"}},
	{"电脑", []string{"dian", "nao"}},
	{"软件", []string{"ruan", "jian"}},
	{"性能", []string{"xing", "neng"}},
	{"词典", []string{"ci", "dian"}},
	{"开关", []string{"kai", "guan"}},
	{"启用", []string{"qi", "yong"}},
	{"设置", []string{"she", "zhi"}},
	{"删除", []string{"shan", "chu"}},
	{"文字", []string{"wen", "zi"}},
	{"日语", []string{"ri", "yu"}},
	{"中文", []string{"zhong", "wen"}},
	{"英语", []string{"ying", "yu"}},
	{"俄语", []string{"e", "yu"}},
}

// Single-character colloquial Mandarin overrides where Unihan/go-pinyin's first
// listed reading can be an uncommon surname or literary pronunciation.
var zhCharPinyinOverride = map[rune]string{
	'的': "de", '了': "le", '着': "zhe", '得': "de", '么': "me", '吗': "ma",
	'呢': "ne", '吧': "ba", '啊': "a", '呀': "ya", '啦': "la", '嘛': "ma",
	'哦': "o", '嗯': "n", '谁': "shei", '这': "zhe", '那': "na", '哪': "na",
	'没': "mei", '都': "dou", '还': "hai", '和': "he", '为': "wei", '给': "gei",
	'长': "chang", '重': "zhong", '行': "xing", '发': "fa", '乐': "le", '觉': "jue",
	'只': "zhi", '好': "hao", '会': "hui", '要': "yao", '看': "kan", '干': "gan",
	'间': "jian", '教': "jiao", '便': "bian", '难': "nan", '漂': "piao", '数': "shu",
	'调': "tiao", '差': "cha", '转': "zhuan", '载': "zai", '中': "zhong", '处': "chu",
	'应': "ying", '切': "qie", '参': "can", '系': "xi", '假': "jia", '空': "kong",
	'分': "fen", '少': "shao", '种': "zhong", '背': "bei", '倒': "dao", '更': "geng",
	'量': "liang", '传': "chuan", '降': "jiang", '省': "sheng", '弹': "tan", '模': "mo",
	'相': "xiang", '当': "dang", '朝': "chao", '曲': "qu", '率': "lv", '落': "luo",
	'露': "lu", '血': "xue", '角': "jiao", '解': "jie", '把': "ba", '薄': "bao",
	'藏': "cang", '称': "cheng", '乘': "cheng", '冲': "chong", '臭': "chou", '单': "dan",
	'担': "dan", '度': "du", '恶': "e", '缝': "feng", '供': "gong", '观': "guan",
	'冠': "guan", '广': "guang", '喝': "he", '核': "he", '划': "hua", '混': "hun",
	'几': "ji", '济': "ji", '夹': "jia", '将': "jiang", '强': "qiang", '结': "jie",
	'禁': "jin", '尽': "jin", '劲': "jin", '卷': "juan", '卡': "ka", '壳': "ke",
	'累': "lei", '秘': "mi", '宁': "ning", '弄': "nong", '胖': "pang", '铺': "pu",
	'奇': "qi", '齐': "qi", '圈': "quan", '任': "ren", '撒': "sa", '散': "san",
	'扫': "sao", '舍': "she", '什': "shen", '盛': "sheng", '识': "shi", '似': "si",
	'宿': "su", '提': "ti", '吐': "tu", '鲜': "xian", '兴': "xing", '削': "xue",
	'压': "ya", '咽': "yan", '燕': "yan", '与': "yu", '约': "yue", '晕': "yun",
	'脏': "zang", '扎': "zha", '炸': "zha", '占': "zhan", '涨': "zhang", '折': "zhe",
	'正': "zheng", '挣': "zheng", '爪': "zhua", '装': "zhuang", '钻': "zuan", '作': "zuo",
	'地': "di", '个': "ge", '别': "bie", '不': "bu", '一': "yi", '二': "er",
	'两': "liang", '俩': "lia", '咱': "zan", '啥': "sha", '咋': "za", '哇': "wa",
	'喂': "wei", '嗨': "hai", '哼': "heng", '唉': "ai", '哎': "ai", '哟': "yo",
	'〇': "ling",
}

var (
	zhPhraseOnce   sync.Once
	zhPhraseMap    map[string]string
	zhPhraseMaxLen map[rune]int

	validPinyinOnce sync.Once
	validPinyinSet  map[string]bool
)

func loadZhPhrases() {
	zhPhraseOnce.Do(func() {
		pm := make(map[string]string, 3200)
		ml := make(map[rune]int, 1200)
		add := func(word, syls string) {
			if word == "" || syls == "" {
				return
			}
			pm[word] = syls
			first, _ := utf8.DecodeRuneInString(word)
			if rc := utf8.RuneCountInString(word); rc > ml[first] {
				ml[first] = rc
			}
		}
		if gr, err := gzip.NewReader(bytes.NewReader(zhPhrasesGZ)); err == nil {
			sc := bufio.NewScanner(gr)
			for sc.Scan() {
				line := sc.Text()
				if line == "" || line[0] == '#' {
					continue
				}
				if tab := strings.IndexByte(line, '\t'); tab > 0 {
					add(line[:tab], line[tab+1:])
				}
			}
			_ = gr.Close()
		}
		// Curated high-frequency phrases always take precedence (and group into
		// single smooth multi-syllable morphemes even when readings match defaults).
		for _, e := range zhPolyPhrases {
			add(e.text, strings.Join(e.syls, " "))
		}
		zhPhraseMap = pm
		zhPhraseMaxLen = ml
	})
}

func loadValidPinyinSet() {
	validPinyinOnce.Do(func() {
		set := make(map[string]bool, 460)
		for _, raw := range pinyin.PinyinDict {
			for _, part := range strings.Split(raw, ",") {
				if s := canonicalPinyinSyllable(normalizePinyinSyllable(part)); s != "" {
					set[s] = true
				}
			}
		}
		for k := range zhSpecialSyllableKata {
			if k == "yo0" {
				continue
			}
			set[k] = true
		}
		validPinyinSet = set
	})
}

func canonicalPinyinSyllable(s string) string {
	switch s {
	case "lue":
		return "lve"
	case "nue":
		return "nve"
	}
	if len(s) >= 2 && s[1] == 'v' && (s[0] == 'j' || s[0] == 'q' || s[0] == 'x' || s[0] == 'y') {
		return s[:1] + "u" + s[2:]
	}
	return s
}

// splitConcatPinyin segments an unspaced lowercase ASCII pinyin run (e.g.
// "chongyin" -> ["chong","yin"], "binguan" -> ["bin","guan"]) via DP minimizing
// syllable count and breaking ties toward longer leftmost syllables.
func splitConcatPinyin(tok string) ([]string, bool) {
	if tok == "" {
		return nil, false
	}
	loadValidPinyinSet()
	if c := canonicalPinyinSyllable(tok); validPinyinSet[c] {
		return []string{c}, true
	}
	n := len(tok)
	const inf = 1 << 20
	dp := make([]int, n+1)
	next := make([]int, n+1)
	for i := 0; i < n; i++ {
		dp[i] = inf
	}
	dp[n] = 0
	for i := n - 1; i >= 0; i-- {
		maxEnd := i + 6
		if maxEnd > n {
			maxEnd = n
		}
		for end := maxEnd; end > i; end-- {
			if dp[end] == inf {
				continue
			}
			sub := canonicalPinyinSyllable(tok[i:end])
			// Do not split standalone nasal interjections inside concatenated words
			// (avoids falsely parsing English words like "tom" or "mon").
			if sub == "m" || sub == "n" || sub == "ng" {
				continue
			}
			if !validPinyinSet[sub] {
				continue
			}
			if cand := 1 + dp[end]; cand < dp[i] {
				dp[i] = cand
				next[i] = end
			}
		}
	}
	if dp[0] == inf {
		return nil, false
	}
	var out []string
	for i := 0; i < n; i = next[i] {
		out = append(out, canonicalPinyinSyllable(tok[i:next[i]]))
	}
	return out, true
}

// pinyinPhraseToKatakana converts a Mandarin pinyin string into approximate
// katakana. Accepts space-separated ("chong yin"), tone-numbered ("chong2 yin1"),
// tone-marked ("chóngyīn"), apostrophe-separated ("xi'an"), u:/v/ü umlauts
// ("lv", "lǜ", "lu:4"), and concatenated pinyin ("chongyin", "binguan").
// Returns ("", false) if any token is not valid Mandarin pinyin.
func pinyinPhraseToKatakana(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	raw = strings.ReplaceAll(raw, "u:", "v")
	raw = strings.ReplaceAll(raw, "U:", "v")

	var tokens []string
	var cur strings.Builder
	flushTok := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(raw) {
		if m, ok := toneStripRepl[r]; ok {
			cur.WriteRune(m)
			continue
		}
		if r >= 'a' && r <= 'z' {
			cur.WriteRune(r)
			continue
		}
		if unicode.IsSpace(r) || (r >= '1' && r <= '5') || r == '\'' || r == '’' || r == '-' || r == '·' || r == '_' {
			flushTok()
			continue
		}
		return "", false
	}
	flushTok()
	if len(tokens) == 0 {
		return "", false
	}
	var kb strings.Builder
	for _, tok := range tokens {
		syls, ok := splitConcatPinyin(tok)
		if !ok {
			return "", false
		}
		for _, s := range syls {
			k := pinyinSyllableToKatakana(s)
			if k == "" {
				return "", false
			}
			kb.WriteString(k)
		}
	}
	if kb.Len() == 0 {
		return "", false
	}
	return kb.String(), true
}

var toneStripRepl = map[rune]rune{
	'ā': 'a', 'á': 'a', 'ǎ': 'a', 'à': 'a',
	'ē': 'e', 'é': 'e', 'ě': 'e', 'è': 'e', 'ê': 'e', 'ế': 'e', 'ề': 'e',
	'ī': 'i', 'í': 'i', 'ǐ': 'i', 'ì': 'i',
	'ō': 'o', 'ó': 'o', 'ǒ': 'o', 'ò': 'o',
	'ū': 'u', 'ú': 'u', 'ǔ': 'u', 'ù': 'u',
	'ǖ': 'v', 'ǘ': 'v', 'ǚ': 'v', 'ǜ': 'v', 'ü': 'v',
	'ń': 'n', 'ň': 'n', 'ǹ': 'n', 'ḿ': 'm',
}

func normalizePinyinSyllable(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if m, ok := toneStripRepl[r]; ok {
			b.WriteRune(m)
			continue
		}
		if r >= 'a' && r <= 'z' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// hanziToPinyin returns the primary tone-stripped Mandarin pinyin syllable
// (with ü encoded as 'v') for r, or "" if r is not in the CJK pinyin table.
func hanziToPinyin(r rune) string {
	if s, ok := zhCharPinyinOverride[r]; ok {
		return s
	}
	raw, ok := pinyin.PinyinDict[int(r)]
	if !ok || raw == "" {
		return ""
	}
	if comma := strings.IndexByte(raw, ','); comma >= 0 {
		raw = raw[:comma]
	}
	return normalizePinyinSyllable(raw)
}

// hanziToKatakana converts a single Han rune to approximate Japanese katakana,
// returning ("", false) only if r has no Mandarin pinyin reading at all.
func hanziToKatakana(r rune) (string, bool) {
	syl := hanziToPinyin(r)
	if syl == "" {
		return "", false
	}
	k := pinyinSyllableToKatakana(syl)
	if k == "" {
		return "", false
	}
	return k, true
}

// matchZhPhrase checks for the longest multi-character Mandarin polyphone phrase
// starting at s[pos:], returning the matched surface substring and space-separated
// normalized pinyin syllables (zero-allocation on common phrase lengths <= 15).
func matchZhPhrase(s string, pos int) (string, string, bool) {
	loadZhPhrases()
	first, firstLen := utf8.DecodeRuneInString(s[pos:])
	if firstLen == 0 {
		return "", "", false
	}
	maxL := zhPhraseMaxLen[first]
	if maxL < 2 {
		return "", "", false
	}
	var stackEnds [16]int
	ends := stackEnds[:]
	if maxL+1 > len(ends) {
		ends = make([]int, maxL+1)
	}
	off := pos + firstLen
	ends[1] = off
	avail := 1
	for avail < maxL && off < len(s) {
		_, rl := utf8.DecodeRuneInString(s[off:])
		if rl == 0 {
			break
		}
		off += rl
		avail++
		ends[avail] = off
	}
	for l := avail; l >= 2; l-- {
		sub := s[pos:ends[l]]
		if syls, ok := zhPhraseMap[sub]; ok {
			return sub, syls, true
		}
	}
	return "", "", false
}

// Direct mappings for zero-initial, standalone nasal, and special Mandarin syllables.
var zhSpecialSyllableKata = map[string]string{
	"a": "ア", "o": "オ", "e": "アー", "er": "アール",
	"ai": "アイ", "ei": "エイ", "ao": "アオ", "ou": "オウ",
	"an": "アン", "en": "エン", "ang": "アン", "eng": "オン",
	"m": "ム", "n": "ン", "ng": "ン", "hm": "フム", "hng": "フン",
	// y- syllables
	"yi": "イー", "ya": "ヤ", "ye": "イェ", "yo": "ヨ", "yao": "ヤオ", "you": "ヨウ",
	"yan": "イェン", "yin": "イン", "yang": "ヤン", "ying": "イン",
	"yu": "ユー", "yue": "ユエ", "yuan": "ユエン", "yun": "ユン", "yong": "ヨン",
	// w- syllables
	"wu": "ウー", "wa": "ワ", "wo": "ウォ", "wai": "ワイ", "wei": "ウェイ",
	"wan": "ワン", "wen": "ウェン", "wang": "ワン", "weng": "ウォン",
	// Standalone apical/retroflex 'i' syllables (NOT palatal [i]!)
	"zi": "ズ", "ci": "ツ", "si": "ス",
	"zhi": "ジ", "chi": "チ", "shi": "シ", "ri": "リ",
	// Common short particles & distinct nuances
	"de": "ダ", "le": "ラ", "me": "マ", "ne": "ナ", "ge": "ガ", "zhe": "ジャ",
	"biang": "ビャン", "bong": "ボン", "cei": "ツェイ", "chua": "チュワ",
	"den": "デン", "dia": "ディア", "fiao": "フィアオ", "fo": "フォ", "fou": "フォウ",
	"kei": "ケイ", "lo": "ロ", "nou": "ノウ", "nun": "ヌン", "rua": "ルワ",
	"sei": "セイ", "tei": "テイ", "wong": "ウォン", "zhei": "ジェイ", "shei": "シェイ",
	"din": "ディン", "tin": "ティン", "kiu": "キウ", "gi": "ギ", "ka": "カ",
	"yo0": "ヨ",
}

// pinyinSyllableToKatakana converts any normalized tone-free Mandarin pinyin
// syllable (with ü as 'v') into katakana composed strictly of sequences handled
// by kataDigraph and kataMono.
func pinyinSyllableToKatakana(syl string) string {
	if syl == "" {
		return ""
	}
	if k, ok := zhSpecialSyllableKata[syl]; ok {
		return k
	}
	var ini, fin string
	switch {
	case strings.HasPrefix(syl, "zh"):
		ini, fin = "zh", syl[2:]
	case strings.HasPrefix(syl, "ch"):
		ini, fin = "ch", syl[2:]
	case strings.HasPrefix(syl, "sh"):
		ini, fin = "sh", syl[2:]
	default:
		switch syl[0] {
		case 'b', 'p', 'm', 'f', 'd', 't', 'n', 'l', 'g', 'k', 'h', 'j', 'q', 'x', 'r', 'z', 'c', 's':
			ini, fin = syl[:1], syl[1:]
		default:
			ini, fin = "", syl
		}
	}
	if ini == "" {
		// Rare dialectal zero-initial fallbacks (e.g. "ia", "ua", "vn").
		if k, ok := zhSpecialSyllableKata["y"+fin]; ok {
			return k
		}
		if k, ok := zhSpecialSyllableKata["w"+fin]; ok {
			return k
		}
		if strings.HasPrefix(fin, "e") {
			return "エ"
		}
		return "ア"
	}

	// Palatals j, q, x: 'u' is always [y] (ü).
	switch ini {
	case "j", "q", "x":
		var ci, cya, cyu, cye, cyo string
		switch ini {
		case "j":
			ci, cya, cyu, cye, cyo = "ジ", "ジャ", "ジュ", "ジェ", "ジョ"
		case "q":
			ci, cya, cyu, cye, cyo = "チ", "チャ", "チュ", "チェ", "チョ"
		case "x":
			ci, cya, cyu, cye, cyo = "シ", "シャ", "シュ", "シェ", "ショ"
		}
		switch fin {
		case "i":
			return ci
		case "ia":
			return cya
		case "ie":
			return cye
		case "iao":
			return cya + "オ"
		case "iu", "iou":
			return ci + "ウ"
		case "ian":
			return cye + "ン"
		case "in":
			return ci + "ン"
		case "iang":
			return cya + "ン"
		case "ing":
			return ci + "ン"
		case "u", "v":
			return cyu
		case "ue", "ve":
			return cyu + "エ"
		case "uan", "van":
			return cyu + "エン"
		case "un", "vn":
			return cyu + "ン"
		case "iong":
			return cyo + "ン"
		case "a":
			return cya
		case "o":
			return cyo
		case "e":
			return cye
		default:
			return ci
		}
	}

	// Retroflexes zh, ch, sh.
	switch ini {
	case "zh", "ch", "sh":
		var ca, ci, cu, ce, co string
		switch ini {
		case "zh":
			ca, ci, cu, ce, co = "ジャ", "ジ", "ジュ", "ジェ", "ジョ"
		case "ch":
			ca, ci, cu, ce, co = "チャ", "チ", "チュ", "チェ", "チョ"
		case "sh":
			ca, ci, cu, ce, co = "シャ", "シ", "シュ", "シェ", "ショ"
		}
		switch fin {
		case "i":
			return ci
		case "a":
			return ca
		case "e":
			return ca + "ー"
		case "ai":
			return ca + "イ"
		case "ei":
			return ce + "イ"
		case "ao":
			return ca + "オ"
		case "ou":
			return co + "ウ"
		case "an":
			return ca + "ン"
		case "en":
			return ce + "ン"
		case "ang":
			return ca + "ン"
		case "eng":
			return co + "ン"
		case "ong":
			return co + "ン"
		case "u":
			return cu
		case "ua":
			return cu + "ワ"
		case "uo", "o":
			return cu + "オ"
		case "uai":
			return cu + "ワイ"
		case "ui", "uei":
			return cu + "イ"
		case "uan":
			return cu + "ワン"
		case "un", "uen":
			return cu + "ン"
		case "uang":
			return cu + "ワン"
		default:
			return ci
		}
	}

	// Standard initials with 5-row kana bases + optional palatal row.
	type iniRow struct {
		a, i, u, e, o    string
		ya, yu, ye, yo   string
		ua, uo, uRoundO  string // optional overrides for -ua, -uo, -ong
		eBack            string // Mandarin back unrounded -e ([ɤ])
	}
	rows := map[string]iniRow{
		"b": {a: "バ", i: "ビ", u: "ブ", e: "ベ", o: "ボ", ya: "ビャ", yu: "ビュ", ye: "ビェ", yo: "ビョ", uRoundO: "ボン", eBack: "バー"},
		"p": {a: "パ", i: "ピ", u: "プ", e: "ペ", o: "ポ", ya: "ピャ", yu: "ピュ", ye: "ピェ", yo: "ピョ", uRoundO: "ポン", eBack: "パー"},
		"m": {a: "マ", i: "ミ", u: "ム", e: "メ", o: "モ", ya: "ミャ", yu: "ミュ", ye: "ミェ", yo: "ミョ", uRoundO: "モン", eBack: "マー"},
		"f": {a: "ファ", i: "フィ", u: "フ", e: "フェ", o: "フォ", ya: "フィア", yu: "フュ", ye: "フェ", yo: "フョ", uRoundO: "フォン", eBack: "ファー"},
		"d": {a: "ダ", i: "ディ", u: "ドゥ", e: "デ", o: "ド", ya: "ディア", yu: "デュ", ye: "ディエ", yo: "ディオ", uRoundO: "ドン", eBack: "ダー"},
		"t": {a: "タ", i: "ティ", u: "トゥ", e: "テ", o: "ト", ya: "ティア", yu: "テュ", ye: "ティエ", yo: "ティオ", uRoundO: "トン", eBack: "ター"},
		"n": {a: "ナ", i: "ニ", u: "ヌ", e: "ネ", o: "ノ", ya: "ニャ", yu: "ニュ", ye: "ニェ", yo: "ニョ", uRoundO: "ノン", eBack: "ナー"},
		"l": {a: "ラ", i: "リ", u: "ル", e: "レ", o: "ロ", ya: "リャ", yu: "リュ", ye: "リェ", yo: "リョ", uRoundO: "ロン", eBack: "ラー"},
		"g": {a: "ガ", i: "ギ", u: "グ", e: "ゲ", o: "ゴ", ya: "ギャ", yu: "ギュ", ye: "ギェ", yo: "ギョ", ua: "グァ", uo: "グォ", uRoundO: "ゴン", eBack: "ガー"},
		"k": {a: "カ", i: "キ", u: "ク", e: "ケ", o: "コ", ya: "キャ", yu: "キュ", ye: "キェ", yo: "キョ", ua: "クァ", uo: "クォ", uRoundO: "コン", eBack: "カー"},
		"h": {a: "ハ", i: "ヒ", u: "フ", e: "ヘ", o: "ホ", ya: "ヒャ", yu: "ヒュ", ye: "ヒェ", yo: "ヒョ", ua: "ホワ", uo: "フオ", uRoundO: "ホン", eBack: "ハー"},
		"r": {a: "ラ", i: "リ", u: "ル", e: "レ", o: "ロ", ya: "リャ", yu: "リュ", ye: "リェ", yo: "リョ", uRoundO: "ロン", eBack: "ラー"},
		"z": {a: "ザ", i: "ズィ", u: "ズ", e: "ゼ", o: "ゾ", ya: "ザ", yu: "ズ", ye: "ゼ", yo: "ゾ", uo: "ズオ", uRoundO: "ゾン", eBack: "ザー"},
		"c": {a: "ツァ", i: "ツィ", u: "ツ", e: "ツェ", o: "ツォ", ya: "ツァ", yu: "ツ", ye: "ツェ", yo: "ツォ", uo: "ツォ", uRoundO: "ツォン", eBack: "ツァー"},
		"s": {a: "サ", i: "スィ", u: "ス", e: "セ", o: "ソ", ya: "サ", yu: "ス", ye: "セ", yo: "ソ", uo: "スオ", uRoundO: "ソン", eBack: "サー"},
	}
	rw, ok := rows[ini]
	if !ok {
		return "ア"
	}
	switch fin {
	case "a":
		return rw.a
	case "o":
		if ini == "b" || ini == "p" || ini == "m" {
			return rw.o
		}
		return rw.o
	case "e":
		return rw.eBack
	case "ai":
		return rw.a + "イ"
	case "ei":
		return rw.e + "イ"
	case "ao":
		return rw.a + "オ"
	case "ou":
		return rw.o + "ウ"
	case "an":
		return rw.a + "ン"
	case "en":
		if ini == "f" || ini == "b" || ini == "p" || ini == "m" || ini == "w" {
			return rw.e + "ン"
		}
		return rw.e + "ン"
	case "ang":
		return rw.a + "ン"
	case "eng":
		if ini == "f" || ini == "b" || ini == "p" || ini == "m" || ini == "h" || ini == "g" || ini == "k" || ini == "d" || ini == "t" || ini == "n" || ini == "l" || ini == "r" || ini == "z" || ini == "c" || ini == "s" {
			return rw.uRoundO
		}
		return rw.e + "ン"
	case "ong":
		return rw.uRoundO
	case "i":
		return rw.i
	case "ia":
		return rw.ya
	case "ie":
		return rw.ye
	case "iao":
		if ini == "d" || ini == "t" {
			return rw.i + "アオ"
		}
		return rw.ya + "オ"
	case "iu", "iou":
		return rw.i + "ウ"
	case "ian":
		if ini == "d" || ini == "t" {
			return rw.i + "エン"
		}
		return rw.i + "エン"
	case "in":
		return rw.i + "ン"
	case "iang":
		return rw.ya + "ン"
	case "ing":
		return rw.i + "ン"
	case "u":
		return rw.u
	case "ua":
		if rw.ua != "" {
			return rw.ua
		}
		return rw.u + "ワ"
	case "uo":
		if rw.uo != "" {
			return rw.uo
		}
		return rw.u + "オ"
	case "uai":
		if ini == "h" {
			return "ホワイ"
		}
		return rw.u + "ワイ"
	case "ui", "uei":
		if ini == "h" {
			return "ホイ"
		}
		return rw.u + "イ"
	case "uan":
		if ini == "h" {
			return "ホワン"
		}
		return rw.u + "ワン"
	case "un", "uen":
		return rw.u + "ン"
	case "uang":
		if ini == "h" {
			return "ホワン"
		}
		return rw.u + "ワン"
	case "v":
		return rw.yu + "ー"
	case "ve":
		return rw.yu + "エ"
	case "van":
		return rw.yu + "エン"
	case "vn":
		return rw.yu + "ン"
	default:
		// Defensive fallback for any rare extension syllable (never return empty).
		if strings.HasPrefix(fin, "i") {
			return rw.i
		}
		if strings.HasPrefix(fin, "u") {
			return rw.u
		}
		if strings.HasPrefix(fin, "v") {
			return rw.yu
		}
		if strings.HasPrefix(fin, "o") {
			return rw.o
		}
		if strings.HasPrefix(fin, "e") {
			return rw.e
		}
		return rw.a
	}
}

// tokenizeChineseApprox converts Han characters in chunk to Mandarin approximate
// katakana morphemes (honoring polyphone phrases first, then user_dict.csv, then
// full ~41,900-char go-pinyin lookup), leaving kana, ASCII, Cyrillic, and
// punctuation to tokenizeForeignAware.
func (fe *JapaneseFrontend) tokenizeChineseApprox(chunk string, opts SynthOptions) []Morpheme {
	var out []Morpheme
	var buf strings.Builder
	flush := func() {
		if buf.Len() == 0 {
			return
		}
		sub := buf.String()
		buf.Reset()
		out = append(out, fe.tokenizeForeignAware(sub, opts.EnglishKatakana, opts.RussianKatakana)...)
	}

	pos := 0
	for pos < len(chunk) {
		if phText, phSyls, ok := matchZhPhrase(chunk, pos); ok {
			flush()
			var kb strings.Builder
			for sStart := 0; sStart < len(phSyls); {
				sp := strings.IndexByte(phSyls[sStart:], ' ')
				var syl string
				if sp < 0 {
					syl = phSyls[sStart:]
					sStart = len(phSyls)
				} else {
					syl = phSyls[sStart : sStart+sp]
					sStart += sp + 1
				}
				if syl != "" {
					kb.WriteString(pinyinSyllableToKatakana(syl))
				}
			}
			out = append(out, Morpheme{
				Surface: phText,
				POS1:    "名詞",
				Pron:    kb.String(),
				AType:   "0",
			})
			pos += len(phText)
			continue
		}
		// Decode next UTF-8 rune.
		var r rune
		var rLen int
		for _, rr := range chunk[pos:] {
			r = rr
			rLen = len(string(rr))
			break
		}
		if unicode.Is(unicode.Han, r) || r == '〇' {
			if kata, ok := hanziToKatakana(r); ok {
				flush()
				out = append(out, Morpheme{
					Surface: chunk[pos : pos+rLen],
					POS1:    "名詞",
					Pron:    kata,
					AType:   "0",
				})
				pos += rLen
				continue
			}
		}
		buf.WriteString(chunk[pos : pos+rLen])
		pos += rLen
	}
	flush()
	return out
}
