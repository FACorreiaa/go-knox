// Package quotes holds the quotes printed by the inspire command and job.
package quotes

var all = []string{
	"Simplicity is the ultimate sophistication. - Leonardo da Vinci",
	"Well begun is half done. - Aristotle",
	"It always seems impossible until it's done. - Nelson Mandela",
	"The best way to predict the future is to invent it. - Alan Kay",
	"Make it work, make it right, make it fast. - Kent Beck",
	"Programs must be written for people to read. - Harold Abelson",
	"Do or do not. There is no try. - Yoda",
	"Small steps every day. - Unknown",
}

// Count returns how many quotes there are.
func Count() int { return len(all) }

// Quote returns the quote at index n, taken modulo the number of quotes.
func Quote(n int) string {
	i := n % len(all)
	if i < 0 {
		i += len(all)
	}
	return all[i]
}
