/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

package thread

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/entity"
)

// labelMu makes reading the last label and inserting the next one a single step.
// Answer runs as one process, so a process-wide lock is enough.
var labelMu sync.Mutex

// InsertLabelled gives the post the next free label of its thread and inserts it.
// A label that is already set is kept unless another post of the thread has it.
func InsertLabelled(ctx context.Context, d *data.Data, questionID, prefix string, post *entity.Post, insert func() error) error {
	labelMu.Lock()
	defer labelMu.Unlock()
	var used []string
	for _, table := range []string{"answer", "comment"} {
		var labels []string
		err := d.DB.Context(ctx).Table(table).Cols("label").Where("question_id = ? AND label <> ''", questionID).Find(&labels)
		if err != nil {
			return err
		}
		used = append(used, labels...)
	}
	post.Label = nextLabel(used, prefix, post.Label)
	return insert()
}

func nextLabel(used []string, prefix, wanted string) string {
	last, taken := 0, wanted == ""
	if prefix == "P" {
		last = 1 // the post that opens a discussion is P1
	}
	for _, label := range used {
		taken = taken || label == wanted
		if number, ok := strings.CutPrefix(label, prefix); ok {
			number, _, _ = strings.Cut(number, ".")
			if n, err := strconv.Atoi(number); err == nil {
				last = max(last, n)
			}
		}
	}
	if !taken {
		return wanted
	}
	return fmt.Sprintf("%s%d", prefix, last+1)
}
