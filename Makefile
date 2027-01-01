fmtcheck:
	"$(CURDIR)/scripts/gofmtcheck.sh"

fmtfix:
	gofmt -w ./

vetcheck:
	go vet ./...

copyrightcheck:
	"$(CURDIR)/scripts/copyrightcheck.sh"

copyrightfix:
	@echo "Copyright headers are preserved as-is. Add a notice manually; do not rewrite existing holders."
	@"$(CURDIR)/scripts/copyrightcheck.sh"

check: copyrightcheck vetcheck fmtcheck

fix: copyrightfix fmtfix
