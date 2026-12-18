package pam

// The time zones of access requests (zspTime) are read with
// time.LoadLocation, which looks for the system's zone database. Windows has
// none (only Go installations bring one), so every zone read as UTC there:
// the database is embedded in the executable (about 450 KB), used only when
// the system has none. Imported here because the main package is not the
// one that needs it.
import _ "time/tzdata"
