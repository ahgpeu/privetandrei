#pragma once
#include <stdint.h>
typedef int kern_return_t; typedef unsigned mach_msg_type_number_t; typedef int* task_info_t;
typedef struct {uint64_t phys_footprint,internal,external,reusable,compressed;} task_vm_info_data_t;
#define TASK_VM_INFO_COUNT 1
#define TASK_VM_INFO 22
#define KERN_SUCCESS 0
static inline int mach_task_self(void){return 0;}
static inline kern_return_t task_info(int t,int f,task_info_t i,mach_msg_type_number_t*c){return 1;}
