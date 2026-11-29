package transport

// Guard is the request guard every HTTP transport puts in front of the
// handlers, for specs about CORS, which only the tailnet admits.
var Guard = guard
