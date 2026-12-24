"""Only bounded choices enter the model. No free text, identities or tools."""

import re
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, model_validator
from tesserix_adk.core import Agent, AgentDefinition, BudgetLimits, Owner

CUISINES = {
    "Indian",
    "North Indian",
    "South Indian",
    "Chinese",
    "Continental",
    "Bakery",
    "Snacks",
    "Beverages",
    "Other",
    "Thai",
    "Italian",
    "Middle Eastern",
    "Pacific",
    "Bengali",
    "Gujarati",
    "Rajasthani",
    "Punjabi",
    "Mughlai",
    "Kerala",
    "Hyderabadi",
    "Street Food",
    "Maharashtrian",
    "Bihari",
    "Chettinad",
    "Awadhi",
    "Konkani",
    "Andhra",
    "Healthy",
    "Desserts",
}
PROMPT = """Fe3dr kitchen editor. Write plain English for one onboarding task. No links, contacts, prices, dietary or safety claims, credentials, legal advice or invented facts. No markdown. Return description and tags only.
Kitchen: Write a warm first-person customer-facing introduction of 80 to 250 characters based only on the kitchen type and cuisines. Mixed means meals and baking. Do not name specific dishes in the introduction. Separately propose three short plausible dish names as optional specialty tags for the chef to confirm.
Customer: Briefly explain a food pairing and suggest up to three complementary unselected cuisine tags from North Indian, South Indian, Chinese, Continental, Italian, Street Food, Desserts. Never infer allergies or diet.
Vehicle: Give a concise checklist to copy make, model, year, colour and registration accurately from the vehicle registration and licence number from the licence. Do not invent values. No tags.
Staff: Explain how to label the indicated job and suggest two concise job title tags. Titles are labels only. Never grant or recommend access or permissions."""


class Choices(BaseModel):
    model_config = ConfigDict(extra="forbid")
    vertical: Literal["kitchen", "bakery", "mixed", "customer", "vehicle", "staff"]
    cuisines: list[str] = Field(default_factory=list, max_length=18)
    option: str = ""

    @model_validator(mode="after")
    def validate_choices(self):
        options = {
            "vehicle": {"bike", "scooter", "car", "van"},
            "staff": {"support", "fleet_manager", "delivery_ops", "admin"},
        }
        if self.vertical in options:
            if self.cuisines or self.option not in options[self.vertical]:
                raise ValueError
        elif self.option or not self.cuisines or not set(self.cuisines) <= CUISINES:
            raise ValueError
        return self

    @property
    def app(self) -> str:
        return {"staff": "admin", "vehicle": "delivery", "customer": "customer"}.get(
            self.vertical, "vendor"
        )

    def prompt(self):
        if self.option:
            return f"{self.vertical.title()}: {self.option}."
        prefix = (
            "Customer"
            if self.vertical == "customer"
            else f"Kitchen: {self.vertical}. Cuisines"
        )
        return f"{prefix}: {', '.join(self.cuisines)}."


class Draft(BaseModel):
    model_config = ConfigDict(extra="forbid")
    description: str = Field(min_length=20, max_length=350)
    tags: list[str] = Field(max_length=4)

    @model_validator(mode="after")
    def check(self):
        if re.search(
            r"[@<>:/\d]|\b(?:www|certified|guaranteed|allergen|organic|halal|vegan|gluten|nut.free|healthy|password|otp)\b",
            self.description + " " + " ".join(self.tags),
            re.IGNORECASE,
        ):
            raise ValueError
        if any(
            not re.fullmatch(r"[A-Za-z][A-Za-z &'-]{1,34}", tag) for tag in self.tags
        ):
            raise ValueError
        return self


def writer(model: str, app: str):
    return AgentDefinition.declared(
        agent=Agent(
            name=f"fe3dr-{app}-onboarding",
            version="1.0.0",
            model=model,
            instructions=PROMPT,
            output_type=Draft,
            budget=BudgetLimits(
                max_input_tokens=2048,
                max_output_tokens=384,
                max_model_calls=1,
                max_iterations=1,
                max_seconds=12,
            ),
            metadata={"capability": "text", "context_kind": "structured"},
        ),
        owner=Owner(
            team="fe3dr",
            service="fe3dr-chef-agent",
            contact="https://github.com/tesserix/ai-agents/issues",
        ),
        evaluation_suite="tests/test_review.py",
        known_tools=(),
    )
