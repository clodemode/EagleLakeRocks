# todo: todo-eagle-lake-rocks-security-review-2026-12-01-updaterock-placeholder-mismatch-dedications-harvestable
Feature: Only a signed-in editor changes a rock, and a change touches only that rock
  Checked by handlers_test.go with the Go standard library only, one test per scenario.
  Every rock and lake in the tests is made up.

  Scenario: A visitor cannot create, update, move or delete
    Given no session
    When each of the four write addresses is posted
    Then each answers 401
    And no rock has changed

  Scenario: Updating a rock saves every field on the form
    Given a signed-in editor
    When the form is saved with every field changed, verified ticked and hidden ticked
    Then the rock reads back with every one of those values
    And the public GeoJSON and CSV no longer list it
    And another rock on the lake is unchanged

  Scenario: Deleting a rock removes only that rock
    Given a signed-in editor and two rocks on a lake
    When delete is posted for one of them
    Then that rock is gone and the other remains

  Scenario: Changing a rock through another lake's address is a 404
    Given a rock on lake "eagle"
    When update, move and delete for that rock are posted under lake "other"
    Then each answers 404
    And the rock is unchanged

  Scenario: Changing a rock that does not exist is a 404
    When update, move and delete for rock 9999 are posted
    Then each answers 404

  Scenario: Moving a rock changes only its position
    Given a signed-in editor
    When a move is posted for a rock
    Then the answer is ok and only its latitude and longitude have changed

  Scenario: A next address that leaves the site is refused at sign-in
    Given the right password
    When sign-in is posted with next "//evil.example", "/\evil.example" or a full address
    Then the redirect is to "/"
    And a next address on this site is still followed

  Scenario: An oversized body is refused
    When a body over 64 KB is posted to sign-in, create, update or move
    Then each answers 413
    And no rock has changed
