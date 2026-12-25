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

package router

import (
	"github.com/apache/answer/internal/base/middleware"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/gin-gonic/gin"
	"github.com/mark3labs/mcp-go/server"
)

// RegisterAgentRouter registers what agents use: MCP, and the import API. Both take only
// agent tokens, and the token's scopes decide what it can do.
func (a *AnswerAPIRouter) RegisterAgentRouter(r *gin.RouterGroup, auth *middleware.AuthUserMiddleware) {
	// Tools are request/response only and each request is authenticated. Avoid
	// retaining client sessions or opening unused server notification streams.
	streamable := server.NewStreamableHTTPServer(a.forumController.NewMCPServer(),
		server.WithStateLess(true),
		server.WithDisableStreaming(true),
	)
	r.Any("/mcp", auth.AgentToken(pat.ScopeRead), gin.WrapH(streamable))
	r.POST("/forum/import", auth.AgentToken(pat.ScopeImport), a.forumController.Import)
}
