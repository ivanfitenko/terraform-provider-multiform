# TEST: root of a case that must be REJECTED - see ../run.sh
# no configuration problem here: the flags given to it are the problem
# (-use-states=global with -preferred-state=local, and the other way round)
terraform {
  required_version = ">= 1.14.0"
}
