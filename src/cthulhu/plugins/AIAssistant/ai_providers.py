#!/usr/bin/env python3
#
# Copyright (c) 2025 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""AI providers for the AI Assistant plugin."""

import logging
import json
import requests
from abc import ABC, abstractmethod

logger = logging.getLogger(__name__)

class AIProvider(ABC):
    """Abstract base class for AI providers."""
    
    def __init__(self, api_key=None, model=None, **kwargs):
        self.api_key = api_key
        self.model = model
        self.kwargs = kwargs
        
    @abstractmethod
    def describe_screen(self, screenshot_data, accessibility_data):
        """Generate a description of the current screen."""
        pass
        
    @abstractmethod
    def answer_question(self, question, screenshot_data, accessibility_data):
        """Answer a question about the current screen/focus."""
        pass
        
    @abstractmethod
    def suggest_actions(self, request, screenshot_data, accessibility_data):
        """Suggest actions to accomplish a user's request."""
        pass
        
    def _prepare_system_prompt(self, task_type):
        """Prepare system prompt based on task type."""
        base_prompt = """You are an AI assistant helping a screen reader user navigate and interact with computer applications. You have access to:

1. A screenshot of the current screen
2. Detailed accessibility tree information about UI elements
3. Information about the currently focused element

The user is using the Cthulhu screen reader, so they cannot see the screen visually. Your responses should be clear, concise, and focused on accessibility.

"""
        
        if task_type == "describe":
            return base_prompt + """Your task: Provide a clear, structured description of what's on the screen. Focus on:
- Main UI elements and their layout
- Current focus location
- Available actions and navigation options
- Any important visual information not captured in accessibility data

Keep descriptions concise but informative."""

        elif task_type == "question":
            return base_prompt + """Your task: Answer the user's question about the current screen or focused element. Use both the screenshot and accessibility data to provide accurate, helpful information.

Be specific and actionable in your responses."""

        elif task_type == "action":
            return base_prompt + """Your task: Analyze the user's action request and suggest specific steps to accomplish it. Consider:
- Current focus and context
- Available UI elements that can accomplish the task
- Safest and most efficient approach
- Any potential risks or confirmations needed

Provide step-by-step instructions that can be executed via accessibility APIs."""

        return base_prompt


class ClaudeProvider(AIProvider):
    """Claude AI provider using Anthropic's API."""
    
    def __init__(self, api_key, model="claude-3-5-sonnet-20241022", **kwargs):
        super().__init__(api_key, model, **kwargs)
        self.base_url = "https://api.anthropic.com/v1/messages"
        self.headers = {
            "Content-Type": "application/json",
            "X-API-Key": self.api_key,
            "anthropic-version": "2023-06-01"
        }
        
    def describe_screen(self, screenshot_data, accessibility_data):
        """Generate a description using Claude."""
        try:
            prompt = self._build_prompt("describe", None, accessibility_data)
            return self._make_request(prompt, screenshot_data)
        except Exception as e:
            logger.error(f"Claude describe error: {e}")
            return f"Error getting screen description: {e}"
            
    def answer_question(self, question, screenshot_data, accessibility_data):
        """Answer a question using Claude."""
        try:
            prompt = self._build_prompt("question", question, accessibility_data)
            return self._make_request(prompt, screenshot_data)
        except Exception as e:
            logger.error(f"Claude question error: {e}")
            return f"Error answering question: {e}"
            
    def suggest_actions(self, request, screenshot_data, accessibility_data):
        """Suggest actions using Claude."""
        try:
            prompt = self._build_prompt("action", request, accessibility_data)
            return self._make_request(prompt, screenshot_data)
        except Exception as e:
            logger.error(f"Claude action error: {e}")
            return f"Error suggesting actions: {e}"
            
    def _build_prompt(self, task_type, user_input, accessibility_data):
        """Build the complete prompt for Claude."""
        prompt = f"Current accessibility information:\n```json\n{json.dumps(accessibility_data, indent=2)}\n```\n\n"
        
        if task_type == "describe":
            prompt += "Please describe what's on this screen."
        elif task_type == "question":
            prompt += f"User question: {user_input}"
        elif task_type == "action":
            prompt += f"User wants to: {user_input}\n\nPlease suggest specific steps to accomplish this."
            
        return prompt
        
    def _make_request(self, prompt, screenshot_data):
        """Make request to Claude API."""
        try:
            # Prepare the message content
            content = [
                {
                    "type": "text",
                    "text": prompt
                }
            ]
            
            # Add screenshot if available
            if screenshot_data:
                content.append({
                    "type": "image",
                    "source": {
                        "type": "base64",
                        "media_type": f"image/{screenshot_data['format']}",
                        "data": screenshot_data['data']
                    }
                })
            
            payload = {
                "model": self.model,
                "max_tokens": 1000,
                "messages": [
                    {
                        "role": "user",
                        "content": content
                    }
                ],
                "system": self._prepare_system_prompt("describe")  # Will be made dynamic later
            }
            
            response = requests.post(
                self.base_url,
                headers=self.headers,
                json=payload,
                timeout=30
            )
            
            if response.status_code == 200:
                result = response.json()
                return result['content'][0]['text']
            else:
                error_msg = f"Claude API error {response.status_code}: {response.text}"
                logger.error(error_msg)
                return error_msg
                
        except requests.RequestException as e:
            error_msg = f"Network error contacting Claude: {e}"
            logger.error(error_msg)
            return error_msg
        except Exception as e:
            error_msg = f"Unexpected error with Claude API: {e}"
            logger.error(error_msg)
            return error_msg


class OllamaProvider(AIProvider):
    """Ollama local AI provider."""
    
    def __init__(self, model="llama3.2-vision", base_url="http://localhost:11434", **kwargs):
        super().__init__(model=model, **kwargs)
        self.base_url = base_url
        
    def describe_screen(self, screenshot_data, accessibility_data):
        """Generate a description using Ollama."""
        try:
            prompt = self._build_prompt("describe", None, accessibility_data)
            return self._make_request(prompt, screenshot_data)
        except Exception as e:
            logger.error(f"Ollama describe error: {e}")
            return f"Error getting screen description: {e}"
            
    def answer_question(self, question, screenshot_data, accessibility_data):
        """Answer a question using Ollama."""
        try:
            prompt = self._build_prompt("question", question, accessibility_data)
            return self._make_request(prompt, screenshot_data)
        except Exception as e:
            logger.error(f"Ollama question error: {e}")
            return f"Error answering question: {e}"
            
    def suggest_actions(self, request, screenshot_data, accessibility_data):
        """Suggest actions using Ollama."""
        try:
            prompt = self._build_prompt("action", request, accessibility_data)
            return self._make_request(prompt, screenshot_data)
        except Exception as e:
            logger.error(f"Ollama action error: {e}")
            return f"Error suggesting actions: {e}"
            
    def _build_prompt(self, task_type, user_input, accessibility_data):
        """Build the complete prompt for Ollama."""
        system_prompt = self._prepare_system_prompt(task_type)
        
        prompt = f"{system_prompt}\n\nCurrent accessibility information:\n```json\n{json.dumps(accessibility_data, indent=2)}\n```\n\n"
        
        if task_type == "describe":
            prompt += "Please describe what's on this screen."
        elif task_type == "question":
            prompt += f"User question: {user_input}"
        elif task_type == "action":
            prompt += f"User wants to: {user_input}\n\nPlease suggest specific steps to accomplish this."
            
        return prompt
        
    def _make_request(self, prompt, screenshot_data):
        """Make request to Ollama API."""
        try:
            # For Ollama, we'll use the generate endpoint
            payload = {
                "model": self.model,
                "prompt": prompt,
                "stream": False
            }
            
            # Note: Ollama vision support varies by model
            # For now, we'll send text-only requests
            # TODO: Add image support when Ollama vision models are more stable
            
            response = requests.post(
                f"{self.base_url}/api/generate",
                json=payload,
                timeout=60  # Ollama can be slower
            )
            
            if response.status_code == 200:
                result = response.json()
                return result.get('response', 'No response from Ollama')
            else:
                error_msg = f"Ollama API error {response.status_code}: {response.text}"
                logger.error(error_msg)
                return error_msg
                
        except requests.RequestException as e:
            error_msg = f"Network error contacting Ollama: {e}"
            logger.error(error_msg)
            return error_msg
        except Exception as e:
            error_msg = f"Unexpected error with Ollama API: {e}"
            logger.error(error_msg)
            return error_msg


def create_provider(provider_type, **kwargs):
    """Factory function to create AI providers."""
    if provider_type == "claude":
        return ClaudeProvider(**kwargs)
    elif provider_type == "ollama":
        return OllamaProvider(**kwargs)
    else:
        raise ValueError(f"Unknown provider type: {provider_type}")