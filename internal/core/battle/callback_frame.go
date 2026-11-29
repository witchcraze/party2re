package battle

// Arguments is a callback context's copy of the invocation frame's remaining
// arguments. Contexts embed it so their bodies consume arguments with shift.
type Arguments []string

// shift pops the next argument, or returns "" when none remain.
func (a *Arguments) shift() string {
	if len(*a) == 0 {
		return ""
	}
	next := (*a)[0]
	*a = (*a)[1:]
	return next
}

// FrameArguments and FrameTarget expose the frame facts a context carries, so
// registration can bind and copy them back for any embedding context.
func (a *Arguments) FrameArguments() *Arguments { return a }

func (t *TargetContext) FrameTarget() *TargetContext { return t }
