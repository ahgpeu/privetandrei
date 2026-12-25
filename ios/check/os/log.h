#pragma once
typedef void* os_log_t;
static inline os_log_t os_log_create(const char*a,const char*b){return 0;}
#define os_log(l, f, m) ((void)(m))
