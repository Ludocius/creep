package terminal

// Info is what a terminal says about itself.
type Info struct {
	Columns int  // its width now, 0 when it does not say
	ANSI    bool // it obeys ANSI sequences
	Unicode bool // it shows Unicode whatever the locale says
}
