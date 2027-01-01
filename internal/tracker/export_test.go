package tracker

// RealPasswordIterations is what the app uses; the tests run on far fewer, to stay quick.
var RealPasswordIterations = passwordIterations

func init() { passwordIterations = 2 }
