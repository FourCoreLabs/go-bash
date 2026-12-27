package command

// Placeholder marks a command that is registered only to explain that a tool
// is not here. It runs like any other, but which, type and command -v do not
// find it, so a script that looks before it runs gets the true answer.
func Placeholder(c Command) Command { return placeholder{c} }

type placeholder struct{ Command }

// Find is Lookup without the placeholders.
func (r *Registry) Find(name string) (Command, bool) {
	c, ok := r.Lookup(name)
	if _, absent := c.(placeholder); absent {
		return nil, false
	}
	return c, ok
}
