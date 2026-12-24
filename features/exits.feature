Feature: Trade exits

  Scenario: Pattern stop and target
    Given a BUY at 100 with invalidation at 99.5 and reward ratio 2
    Then the stop is 99.5 and the target is 101

  Scenario: Position held too long
    Given max-hold is 60m and a position was opened 2 hours ago
    When the next price arrives
    Then the position is closed with reason "timeout"
