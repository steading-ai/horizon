package config

// ClientSocketPathFor is [ClientSocketPath] with the caller's own socket
// and the system service's named, for specs that cannot create the system
// service's socket.
var ClientSocketPathFor = clientSocketPath
