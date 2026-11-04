// devmysql starts a local MySQL-compatible server with sample data
// (internal/mysql/mysqltest), to develop the database tab without the PAM
// proxy:
//
//	go run ./tools/devmysql
//	PRIVSOCK_DB_DEV="dialect=mysql host=127.0.0.1 port=33306 user=root" …/privsock
package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"

	"privsock/internal/mysql/mysqltest"
)

func main() {
	addr, err := mysqltest.Start("127.0.0.1:33306")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("MySQL prêt sur %s (base shop, utilisateur root sans mot de passe). Ctrl+C pour arrêter.\n", addr)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
}
