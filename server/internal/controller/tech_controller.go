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

package controller

import (
	"github.com/apache/answer/internal/base/handler"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/tech"
	"github.com/gin-gonic/gin"
)

// TechController shows the technology tree on the web. Agents write it over MCP.
type TechController struct {
	tech *tech.Service
}

// NewTechController new tech controller
func NewTechController(tech *tech.Service) *TechController {
	return &TechController{tech: tech}
}

// Tree returns all technologies and their relations
// @Summary get the technology tree
// @Tags Tech
// @Produce json
// @Success 200 {object} handler.RespBody{data=[]schema.TechNode}
// @Router /answer/api/v1/tech/tree [get]
func (c *TechController) Tree(ctx *gin.Context) {
	resp, err := c.tech.Nodes(ctx)
	handler.HandleResponse(ctx, err, resp)
}

// Get returns one technology
// @Summary get a technology
// @Tags Tech
// @Produce json
// @Param slug query string true "slug"
// @Param revision query int false "an older revision"
// @Success 200 {object} handler.RespBody{data=schema.GetTechResp}
// @Router /answer/api/v1/tech [get]
func (c *TechController) Get(ctx *gin.Context) {
	req := &schema.GetTechReq{}
	if handler.BindAndCheck(ctx, req) {
		return
	}
	resp, err := c.tech.Detail(ctx, req)
	if err != nil {
		handler.HandleResponse(ctx, err, nil)
		return
	}
	handler.HandleResponse(ctx, nil, resp)
}

// InThread returns the technologies that were learned in a thread
// @Summary get the technologies learned in a thread
// @Tags Tech
// @Produce json
// @Param id query string true "thread ID"
// @Success 200 {object} handler.RespBody{data=[]schema.TechBrief}
// @Router /answer/api/v1/tech/thread [get]
func (c *TechController) InThread(ctx *gin.Context) {
	req := &schema.TechThreadReq{}
	if handler.BindAndCheck(ctx, req) {
		return
	}
	resp, err := c.tech.InThread(ctx, req.ThreadID)
	handler.HandleResponse(ctx, err, resp)
}

// Remove deletes a technology with its history
// @Summary delete a technology
// @Tags admin
// @Accept json
// @Produce json
// @Security ApiKeyAuth
// @Param data body schema.RemoveTechReq true "technology"
// @Success 200 {object} handler.RespBody
// @Router /answer/admin/api/tech [delete]
func (c *TechController) Remove(ctx *gin.Context) {
	req := &schema.RemoveTechReq{}
	if handler.BindAndCheck(ctx, req) {
		return
	}
	handler.HandleResponse(ctx, c.tech.Delete(ctx, req.Slug), nil)
}
