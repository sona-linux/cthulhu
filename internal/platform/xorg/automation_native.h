// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
#ifndef CTHULHU_AUTOMATION_NATIVE_H
#define CTHULHU_AUTOMATION_NATIVE_H
#include "commands_native.h"
typedef struct CthulhuAutomation CthulhuAutomation;
CthulhuAutomation *cthulhu_automation_begin(unsigned long window, const char *application,
                                            int operation, int x, int y, int width, int height);
int cthulhu_automation_step(CthulhuAutomation *device, int operation, int x, int y, int button,
                            int modifier);
void cthulhu_automation_end(CthulhuAutomation *device);

unsigned long cthulhu_automation_time(unsigned long window, const char *application);

// Reads the X11 foreground client and its WM_CLASS for assistant pointer
// requests. Returns 0 when the foreground is unknown or has no class.
int cthulhu_assistant_foreground(Foreground *result, char *application, int size);

#endif
