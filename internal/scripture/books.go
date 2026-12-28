// Package scripture retrieves the CC0 Figueiredo edition of the Catholic Bible.
package scripture

import (
	"fmt"
	"strings"
	"unicode"
)

type Book struct {
	Code, Abbrev, Name string
	Chapters           int
	Aliases            string // additional alternatives separated by |
}

// Source: Emendatio's pt-figueiredo-1791/index.json (73 books, Vulgate versification).
// ESG and DAG are the Catholic editions of Esther and Daniel.
var books = []Book{
	{"GEN", "Gn", "Gênesis", 50, "gen|génesis"},
	{"EXO", "Ex", "Êxodo", 40, "exod"},
	{"LEV", "Lv", "Levítico", 27, "lev"},
	{"NUM", "Nm", "Números", 36, "num"},
	{"DEU", "Dt", "Deuteronômio", 34, "deut|deuteronómio"},
	{"JOS", "Js", "Josué", 24, "jos"},
	{"JDG", "Jz", "Juízes", 21, "jui"},
	{"RUT", "Rt", "Rute", 4, "rut"},
	{"1SA", "1Sm", "1 Samuel", 31, "1 sam"},
	{"2SA", "2Sm", "2 Samuel", 24, "2 sam"},
	{"1KI", "1Rs", "1 Reis", 22, "1 re"},
	{"2KI", "2Rs", "2 Reis", 25, "2 re"},
	{"1CH", "1Cr", "1 Crônicas", 29, "1 crónicas|1 paralipômenos"},
	{"2CH", "2Cr", "2 Crônicas", 36, "2 crónicas|2 paralipômenos"},
	{"EZR", "Esd", "Esdras", 10, "ezr"},
	{"NEH", "Ne", "Neemias", 13, "nee"},
	{"TOB", "Tb", "Tobias", 14, "tob"},
	{"JDT", "Jt", "Judite", 16, "judit"},
	{"ESG", "Est", "Ester", 16, "et|esther"},
	{"JOB", "Jó", "Jó", 42, "job"},
	{"PSA", "Sl", "Salmos", 150, "sal|salmo|ps"},
	{"PRO", "Pr", "Provérbios", 31, "pv|prov"},
	{"ECC", "Ecl", "Eclesiastes", 12, "ec|coélet|qohelet"},
	{"SNG", "Ct", "Cântico dos Cânticos", 8, "cant|cânticos|cantares"},
	{"WIS", "Sb", "Sabedoria", 19, "sab"},
	{"SIR", "Eclo", "Eclesiástico", 51, "sirac|sirácida"},
	{"ISA", "Is", "Isaías", 66, "isa"},
	{"JER", "Jr", "Jeremias", 52, "jer"},
	{"LAM", "Lm", "Lamentações", 5, "lam"},
	{"BAR", "Br", "Baruc", 6, "bar|baruque"},
	{"EZK", "Ez", "Ezequiel", 48, "eze"},
	{"DAG", "Dn", "Daniel", 14, "dan"},
	{"HOS", "Os", "Oseias", 14, "oséias"},
	{"JOL", "Jl", "Joel", 3, "joe"},
	{"AMO", "Am", "Amós", 9, "amo"},
	{"OBA", "Ab", "Abdias", 1, "abd|obadias"},
	{"JON", "Jn", "Jonas", 4, "jon"},
	{"MIC", "Mq", "Miqueias", 7, "miq|miquéias"},
	{"NAM", "Na", "Naum", 3, "nau"},
	{"HAB", "Hab", "Habacuc", 3, "hc|habacuque"},
	{"ZEP", "Sf", "Sofonias", 3, "sof"},
	{"HAG", "Ag", "Ageu", 2, "age"},
	{"ZEC", "Zc", "Zacarias", 14, "zac"},
	{"MAL", "Ml", "Malaquias", 4, "mal"},
	{"1MA", "1Mc", "1 Macabeus", 16, "1 mac"},
	{"2MA", "2Mc", "2 Macabeus", 15, "2 mac"},
	{"MAT", "Mt", "Mateus", 28, "mat|mattheus|são mateus"},
	{"MRK", "Mc", "Marcos", 16, "mar|são marcos"},
	{"LUK", "Lc", "Lucas", 24, "luc|são lucas"},
	{"JHN", "Jo", "João", 21, "joao|são joão"},
	{"ACT", "At", "Atos dos Apóstolos", 28, "atos|actos dos apóstolos"},
	{"ROM", "Rm", "Romanos", 16, "rom"},
	{"1CO", "1Cor", "1 Coríntios", 16, "1 cor|1 co"},
	{"2CO", "2Cor", "2 Coríntios", 13, "2 cor|2 co"},
	{"GAL", "Gl", "Gálatas", 6, "gal"},
	{"EPH", "Ef", "Efésios", 6, "efe"},
	{"PHP", "Fl", "Filipenses", 4, "fp|fil"},
	{"COL", "Cl", "Colossenses", 4, "col"},
	{"1TH", "1Ts", "1 Tessalonicenses", 5, "1 tes"},
	{"2TH", "2Ts", "2 Tessalonicenses", 3, "2 tes"},
	{"1TI", "1Tm", "1 Timóteo", 6, "1 tim"},
	{"2TI", "2Tm", "2 Timóteo", 4, "2 tim"},
	{"TIT", "Tt", "Tito", 3, "tit"},
	{"PHM", "Fm", "Filêmon", 1, "filémon|filemon"},
	{"HEB", "Hb", "Hebreus", 13, "heb"},
	{"JAS", "Tg", "Tiago", 5, "tia"},
	{"1PE", "1Pe", "1 Pedro", 5, "1 ped"},
	{"2PE", "2Pe", "2 Pedro", 3, "2 ped"},
	{"1JN", "1Jo", "1 João", 5, "1 joao"},
	{"2JN", "2Jo", "2 João", 1, "2 joao"},
	{"3JN", "3Jo", "3 João", 1, "3 joao"},
	{"JUD", "Jd", "Judas", 1, "judas"},
	{"REV", "Ap", "Apocalipse", 22, "apo"},
}
var accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c",
)

func bookKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '.' || r == '-' {
			return -1
		}
		return r
	}, s)
	// Jo is John's common Portuguese abbreviation, while Jó is the book of Job.
	if s == "jó" || s == "jo\u0301" {
		return "job"
	}
	return accents.Replace(s)
}

var byAlias = func() map[string]Book {
	out := map[string]Book{}
	for _, b := range books {
		keys := append([]string{b.Code, b.Abbrev, b.Name}, strings.Split(b.Aliases, "|")...)
		for _, key := range keys {
			k := bookKey(key)
			if k == "" {
				continue
			}
			if existing, ok := out[k]; ok && existing.Code != b.Code {
				panic("ambiguous Scripture alias: " + k)
			}
			out[k] = b
		}
	}
	return out
}()

func Lookup(s string) (Book, bool) { b, ok := byAlias[bookKey(s)]; return b, ok }
func Books() []Book                { return append([]Book(nil), books...) }
func Guide() []string {
	var old, newTest strings.Builder
	old.WriteString("📖 *SCRIPTURA SACRA — ANTIGO TESTAMENTO*\n\n" +
		"Consulte: *!$verbum Jo 3,16*\nTambém: !$verbum JO 3:16 ou !$verbum Jo 3,16-18.\n" +
		"Use as abreviações abaixo ou os nomes completos, em maiúsculas ou minúsculas. A lista informa o total de capítulos.\n\n")
	newTest.WriteString("📖 *SCRIPTURA SACRA — NOVO TESTAMENTO*\n\n")
	for i, b := range books {
		target := &old
		if i >= 46 {
			target = &newTest
		}
		fmt.Fprintf(target, "• *%s* — %s (%d)\n", b.Abbrev, b.Name, b.Chapters)
	}
	old.WriteString("\n*Jó/Job* = livro de Jó; *Jo* = Evangelho de João.\nNumeração da Vulgata.")
	newTest.WriteString("\nTradução: Padre Antônio Pereira de Figueiredo. Fonte: Emendatio (CC0).")
	return []string{old.String(), newTest.String()}
}
