// Package sdk embeds the Go coding loop. Calling applications own provider
// credentials, registered code, permissions and cancellation.
package sdk

import "media-agent/coding/internal/picore"

type Agent = picore.Agent
type Options = picore.Options
type Tool = picore.Tool
type Provider = picore.Provider
type Reply = picore.Reply
type Message = picore.Message
type Call = picore.Call
type Function = picore.Function
type Permit = picore.Permit

// Open locks one project within the given session home. Close after use.
func Open(o Options) (*Agent, error) { return picore.Open(o) }

// DeepSeek loads a Windows current-user DPAPI credential.
func DeepSeek(path string) (Provider, error) { return picore.FromKeyFile(path) }

type Command = picore.Command
type Panel = picore.Panel

type ImageContent = picore.ImageContent
